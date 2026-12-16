package com.mistermorph.console;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInstaller;
import android.os.Build;
import java.io.File;
import java.io.IOException;
import java.io.OutputStream;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

/** Private callback from PackageInstaller. No provider, external storage or installer URI. */
public final class HuiInstallReceiver extends BroadcastReceiver {
    private static final class Request {
        final int session;
        final Activity activity;
        final CountDownLatch done = new CountDownLatch(1);
        boolean presented;
        String result = "failed";

        Request(int session, Activity activity) {
            this.session = session;
            this.activity = activity;
        }
    }

    // Only one worker can commit a session. Ignore callbacks after process death or timeout.
    private static volatile Request pending;

    static String request(Activity activity, File file, HuiReleases.Release release) throws Exception {
        PackageInstaller installer = activity.getPackageManager().getPackageInstaller();
        PackageInstaller.SessionParams params =
                new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        params.setAppPackageName(HuiReleases.PACKAGE);
        params.setSize(release.size);
        // On 28–30 a normal third-party installer already requires user confirmation.
        if (Build.VERSION.SDK_INT >= 31) {
            params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_REQUIRED);
        }
        Request request = new Request(installer.createSession(params), activity);
        PendingIntent callback = null;
        try {
            try (PackageInstaller.Session session = installer.openSession(request.session)) {
                try (OutputStream out = session.openWrite("base.apk", 0, release.size)) {
                    if (!HuiUpdater.verifiedBytes(file, release, out)) throw new IOException("Changed APK");
                    session.fsync(out);
                }
                // PackageInstaller needs to fill in status and its confirmation intent. Give only
                // the system this explicit, session-specific callback to a non-exported receiver.
                int flags = PendingIntent.FLAG_CANCEL_CURRENT;
                if (Build.VERSION.SDK_INT >= 31) flags |= PendingIntent.FLAG_MUTABLE;
                Intent intent = new Intent(activity, HuiInstallReceiver.class);
                callback = PendingIntent.getBroadcast(activity, request.session, intent, flags);
                pending = request;
                session.commit(callback.getIntentSender());
            }
            file.delete();
            // Wait only on the dedicated worker. Android usually replaces our process on success.
            if (!request.done.await(10, TimeUnit.MINUTES)) throw new IOException("Installer timed out");
            return request.result;
        } finally {
            pending = null;
            if (callback != null) callback.cancel();
            if (!"confirmation".equals(request.result)) {
                try {
                    installer.abandonSession(request.session);
                } catch (RuntimeException ignored) {
                    // Android already closed the session.
                }
            }
        }
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onReceive(Context context, Intent intent) {
        Request request = pending;
        if (request == null || request.session != intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)) return;
        int status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Activity activity = request.activity;
            Intent confirmation = intent.getParcelableExtra(Intent.EXTRA_INTENT);
            if (confirmation != null && !request.presented && !activity.isFinishing()
                    && !activity.isDestroyed() && activity.hasWindowFocus()) {
                try {
                    activity.startActivity(confirmation);
                    request.presented = true;
                    return;
                } catch (RuntimeException ignored) {
                    // Report failure to the console and abandon the session.
                }
            }
        } else if (request.presented && status == PackageInstaller.STATUS_FAILURE_ABORTED) {
            request.result = "cancelled";
        } else if (request.presented && status == PackageInstaller.STATUS_SUCCESS) {
            request.result = "confirmation";
        }
        request.done.countDown();
    }
}
