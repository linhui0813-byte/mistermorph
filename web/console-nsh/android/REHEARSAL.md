# MorphHui Android rehearsal

Build from `web/console-nsh`. `scripts/build-android.sh` packages `App.tsx` and the official Android Java host, including the patched `InputBox`, into the nsh release runtime. The default Android ID is `io.github.linhui0813byte.morphhui.rehearsal`. The Java class namespace is **not** the installed package ID. The web/iOS `nsh.json` identity is unchanged. `MORPHHUI_ANDROID_ID` is a build-only override; the upstream `com.mistermorph.console` ID is refused. The script does not install anything.

Use nsh 0.8.0, a JDK on `PATH` (and `JAVA_HOME`), and `ANDROID_HOME`. `NSH_RUNTIME` may point to the extracted `nsh/runtime` directory of the verified `nsh-android.tar.gz` (SHA-256 `ba2014f9539a1872dc2df7b801d13ce2a394ad71d503af991aa11db3cc175449`). With SDK 36.1 instead of 35, set `ANDROID_COMPILE_PLATFORM=android-36.1`; the linked manifest still targets API 35. Without the embedding AAR, set `NSH_ANDROID_SOURCE_CRATE` to the crates.io archive `nsh-platform-android-0.8.0.crate`. The script checks its digest and builds **only the compile classpath** from it. No native host feature is stubbed out.

With a disposable rehearsal keystore and `NSH_KEYSTORE_PASSWORD` supplied privately, build a pair before disposing of the signer:

```sh
for n in 1 2; do
  VERSION="0.3.166-rehearsal.$n" scripts/build-android.sh \
    --build "31660$n" --out "dist-android/rehearsal/MorphHui-rehearsal-$n.apk" \
    --keystore "$REHEARSAL_KEYSTORE" --key-alias rehearsal || exit 1
done
```

Verify package, increasing codes and identical signing-certificate digests **before** installing. Install the first on the confirmed device, change the login page's language without entering credentials, then replace it with the second APK (`adb -s SERIAL install -r ...`). Check the language after relaunch and the unchanged `firstInstallTime`. Never clear the package between builds. Do not use a production key, fall back to a different serial or bypass a signature mismatch by uninstalling. Once the throwaway key is gone, no future signed upgrade to that installation is possible with a fresh key.
