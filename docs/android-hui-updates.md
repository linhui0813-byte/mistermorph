# Updating the standalone Morph Hui Android app

In Settings → System → Updates, **Check for updates** checks the installed Hui app and the connected server independently. The server row and its release notes describe that server. They cannot supply an app update. The Hui button runs no source integration, build, signing or publication.

| Successful app check | Hui row |
| --- | --- |
| A higher Android build has explicit approval | **Update Morph Hui to 0.3.190** (for example) |
| No eligible build and a newer upstream version | **New upstream version available — Morph Hui update pending** |
| No eligible build and upstream is equal or older | **You’re up to date** |

The native host reads only the version in the [upstream community manifest](https://downloads.mistermorph.com/community/latest/update.json). It compares three numeric components with the installed version name. Upstream files never enter the installer. Only a successful check of both public sources can report an app result. An empty fork list is valid. Failed checks, a revoked offer, verification errors and installer failures can be retried with **Check for updates**. No installer link is substituted.

## Versioning the Hui APK

Set `VERSION` to the actual upstream base and `MORPH_HUI_VERSION_CODE` to a separate positive integer greater than every distributed Hui build, including withdrawn builds. For example, `VERSION=0.3.197 MORPH_HUI_VERSION_CODE=3199 scripts/build-hui-android.sh …` keeps Android's `versionName` at `0.3.197`. Do not advance the display version for fork-only work. Verify both values in the signed APK before publication.

The updater uses the code for ordering, so the button can legitimately show the same version as the installed app. Keep just one approved release per upstream version. For another build of that base, withdraw the old approval first and verify that the canonical tag, source and APK refer to the new build before approving it. Do not add build suffixes to the tag, version or APK name.

## Release approval contract

Only trusted fork maintainers authorized by the owner may approve a build. Restrict write and release automation access accordingly. The trust boundary is control of the public [fork releases](https://github.com/linhui0813-byte/mistermorph/releases) over HTTPS. A release edit by anyone with that access can grant or withdraw approval. The client has no credentials and cannot establish which individual authorized the edit. Android signing identity is an independent requirement.

An approval is exactly one standalone line of the published, stable release body. Use the following template, replacing the placeholder with the **64 lowercase hexadecimal digits of the final signed APK's SHA-256**. This example grants no approval.

```text
MORPH-HUI-ANDROID-APPROVED v1 version=0.3.190 versionCode=3190 asset=Morph-Hui-0.3.190.apk sha256=<digest>
```

- Use exactly the field order, single spaces and case shown. Use a canonical numeric `X.Y.Z` Android version name, a positive decimal Android version code, the tag `hui-vX.Y.Z` and a single matching `Morph-Hui-X.Y.Z.apk`. Keep the marker out of all other prose, including quoted examples. Remove the entire marker line to withdraw approval.
- The release must have a publication timestamp, matching fork release page and one matching uploaded asset. Its GitHub digest must equal `sha256:<digest>`. Its download URL must be exactly `https://github.com/linhui0813-byte/mistermorph/releases/download/hui-vX.Y.Z/Morph-Hui-X.Y.Z.apk`. Other files are ignored. A missing or contradictory digest, duplicate approval, repeated version or code, missing asset or malformed approval fails the check. Drafts, prereleases and unmarked releases never qualify.

## What the client verifies

- The host reads `https://api.github.com/repos/linhui0813-byte/mistermorph/releases` in pages of 30 and selects the greatest approved code strictly above the installed code across all pages. It constructs each page URL itself. The check fails if it cannot reach the end within ten pages, a response exceeds 4 MiB, GitHub rate-limits the request, a timeout occurs or a version is unrecognized. Only the APK request can follow a redirect, once, to `https://release-assets.githubusercontent.com/github-production-release-asset/`. A change of hosting or schema can require a client update.
- A check trusts the approval as the maintainer's attestation that this is a signed Hui APK. No APK is fetched during a check. A tap consumes an opaque offer and downloads at most 256 MiB to private, backup-excluded storage. The host checks the fork again before and after transfer. It checks length and SHA-256, reads the archive with Android's package manager, and compares the exact package `com.mistermorph.console.hui`, complete current signer set, version name and code with the approval and installed app. A historical signer alone is insufficient. Code must still be strictly greater.
- The host hashes the bytes again while staging them in an Android `PackageInstaller` session. Android verifies signatures and enforces installation policy. The app asks for user confirmation, never uninstalls, and never exposes an APK URI. Denying source permission, leaving before the prompt, or cancelling leaves the installed app intact. If Android disallows this source, decide whether to allow it in system settings, then check again. A failed or cancelled attempt needs a fresh check.
- The installer requires Android 9 or later and the standalone Hui APK. Hui bundles lack the install permission and callback. Play-installed copies are also excluded. Ordinary Android, web, desktop and iOS retain their existing update paths.

## Before preparing a release

1. Record the exact custom source commit and intended upstream commit. For FT274 the configured source is `release/hui-v0.3.182` at `d22f2e04`, with the v0.3.182 custom port starting after `ff6925cf`. The fork's `master` mirrors upstream. Verify ancestry and compare both sides from their merge base, including the lists of changed paths and the hunks in shared files. Check the final committed tree includes the intended updater changes. The Hui wrapper packages **committed HEAD**.
2. Review overlaps before any separately authorized integration. The comparison tree `release/hui-v0.3.190` at `e07cefa5` changes the shell bridge, voice/audio handlers, update selection, translations and build scripts. It adds a build-time Play channel including Play APKs and a runtime installer check. Preserve those restrictions if ever integrating there. This implementation targets the configured 0.3.182 tree alone, where the store output is a bundle. Never distribute the standalone updater through Play. Recheck the installed app signing certificate independently of Play upload or upstream credentials.
3. Recheck the Hui package and label, remote Console selection, Solo attention, quota freshness, keyboard behavior and custom channels. Run the combined tree's Console check and parallel suite, manifest tests, native host tests, Go formatting, vet and tests. Under separate release authorization, verify the resulting standalone APK from `web/console-nsh/scripts/build-hui-android.sh` on a disposable emulator. Inspect the final manifest with Android SDK tools. Confirm the package, version name, independent Hui build code, target device compatibility and absence of the installer permission and callback from regular and store builds.
4. Verify the final APK with `apksigner verify --verbose --print-certs` and compare every current signer fingerprint with a trusted installed-build reference. Require the existing Hui signing identity. A default debug signature, a different key or an upstream APK is unsuitable. Independently compute the final SHA-256 and check GitHub's asset digest before any separately authorized approval. Keep private keys and secrets out of the app and release notes.

## Bootstrap and disposable verification

An older client has no Hui updater. Its old Android download button cannot bootstrap this feature. For a separately authorized first upgrade, independently verify an approved, higher-code standalone Hui APK containing this code against the existing installation as above. Open that APK manually through Android's system installer and confirm only an in-place **Update**. Stop on any mismatch or uninstall request. Without the original signing identity there is no supported in-place migration.

The offline tests in `web/console-nsh` use fixture metadata, bytes, signer sets and a fake confirmation boundary. Run `scripts/android-host.sh test` for the JVM checks, `node --test scripts/android-manifest.test.mjs` for distribution safeguards, and `nsh check && scripts/test.sh` for the Console, including `tests/android-hui-update.test.tsx`. These tests do not exercise the system package parser, OEM prompts, signature enforcement or app data migration.

For later end-to-end verification use only a disposable emulator with two already authorized, compatible signed builds and an existing approved release. No live phone, production account, publication or signing is needed for the test.

1. Start with the older updater-enabled build. Save a dummy server entry, select a distinctive language or theme and record the version, code and signer fingerprints. Snapshot the emulator. Keep all data synthetic.
2. Check for updates. Confirm there is exactly one Hui action and no upstream APK action. Tap with permission to install from this source disabled. Verify the retry message and unchanged data, then allow the source on the emulator and check again.
3. Tap the offer and cancel Android's update confirmation. Relaunch and verify the original code, saved server and preference. Repeat the check and confirm the update this time. Relaunch and verify the higher code, same package and signers, saved server and preference. Check again to rule out a reinstall.
4. Restore the snapshot or discard the emulator. Never uninstall to force a pass. If suitable approved builds are unavailable, leave this check pending and use the offline fixtures.
