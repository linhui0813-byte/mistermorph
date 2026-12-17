package com.mistermorph.console;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.os.Build;
import com.longbridge.nsh.NshHostReply;
import com.longbridge.nsh.NshView;
import java.io.File;
import java.io.IOException;
import java.util.Arrays;
import java.util.HashSet;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/** Created only for the direct Hui APK. The application owns the offer across activity recreation. */
final class AndroidHuiUpdates {
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final AtomicBoolean busy = new AtomicBoolean();
    private final HuiUpdater updater = new HuiUpdater(new HuiHttp());

    AndroidHuiUpdates(Context context) {
        // A killed process may have left a partial download. Never reuse it.
        worker.execute(() -> temporary(context).delete());
    }

    private static File temporary(Context context) {
        return new File(context.getNoBackupFilesDir(), "hui-update.apk");
    }

    @SuppressWarnings("deprecation")
    static boolean enabled(Context context) {
        if (!BuildDistribution.STORE.isEmpty() || !HuiReleases.PACKAGE.equals(context.getPackageName()) || Build.VERSION.SDK_INT < 28) return false;
        try {
            PackageManager manager = context.getPackageManager();
            PackageInfo info = manager.getPackageInfo(HuiReleases.PACKAGE, PackageManager.GET_PERMISSIONS);
            // The build puts this permission only in the standalone Hui APK, never a bundle.
            boolean standalone = info.requestedPermissions != null
                    && Arrays.asList(info.requestedPermissions).contains(Manifest.permission.REQUEST_INSTALL_PACKAGES);
            String installer = Build.VERSION.SDK_INT >= 30
                    ? manager.getInstallSourceInfo(HuiReleases.PACKAGE).getInstallingPackageName()
                    : manager.getInstallerPackageName(HuiReleases.PACKAGE);
            return HuiUpdater.supported(info.packageName, Build.VERSION.SDK_INT, standalone, installer);
        } catch (PackageManager.NameNotFoundException | RuntimeException failure) {
            return false;
        }
    }

    void attach(Activity activity, NshView view) {
        view.handle("morph.hui.check", (data, reply) -> submit(activity, false, null, reply));
        view.handle("morph.hui.install", (data, reply) -> submit(activity, true, Json.object(data).get("token"), reply));
    }

    private void submit(Activity activity, boolean install, Object token, NshHostReply reply) {
        if (!busy.compareAndSet(false, true)) {
            reply.resolve(HuiUpdater.error("busy"));
            return;
        }
        worker.execute(() -> {
            Device device = new Device(activity);
            Map<String, Object> result = install ? updater.install(device, token) : updater.check(device);
            busy.set(false);
            activity.runOnUiThread(() -> {
                if (!activity.isDestroyed()) reply.resolve(result);
            });
        });
    }

    private static final class Device implements HuiUpdater.Device {
        private final Activity activity;
        private final PackageManager packages;

        Device(Activity activity) {
            this.activity = activity;
            this.packages = activity.getPackageManager();
        }

        private HuiUpdater.Identity identity(PackageInfo info) throws IOException {
            if (info == null || info.signingInfo == null) throw new IOException("Unreadable package");
            // Signing history may include retired keys. Only compare complete current signer sets.
            Signature[] signers = info.signingInfo.getApkContentsSigners();
            if (signers == null || signers.length == 0) throw new IOException("No signers");
            return new HuiUpdater.Identity(info.packageName, info.versionName, info.getLongVersionCode(),
                    new HashSet<>(Arrays.asList(signers)));
        }

        @Override
        public HuiUpdater.Identity installed() throws Exception {
            if (!enabled(activity)) throw new IOException("Updates unavailable");
            return identity(packages.getPackageInfo(HuiReleases.PACKAGE, PackageManager.GET_SIGNING_CERTIFICATES));
        }

        @Override
        public HuiUpdater.Identity archive(File file) throws IOException {
            return identity(packages.getPackageArchiveInfo(file.getAbsolutePath(), PackageManager.GET_SIGNING_CERTIFICATES));
        }

        @Override
        public boolean canRequestInstall() {
            return packages.canRequestPackageInstalls();
        }

        @Override
        public File temporary() throws IOException {
            File file = AndroidHuiUpdates.temporary(activity);
            if (file.exists() && !file.delete()) throw new IOException("Cannot clear update");
            if (!file.createNewFile()) throw new IOException("Cannot create update");
            return file;
        }

        @Override
        public String requestConfirmation(File file, HuiReleases.Release release) throws Exception {
            return HuiInstallReceiver.request(activity, file, release);
        }
    }
}
