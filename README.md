# Standalone Android verification

This separate branch tests an exact public custom source revision on a hosted runner. The package is built with a disposable test identity. The APK stays on the runner; it is not an update. Production signing, release authorization and publication are outside this workflow. Never merge this control branch into application sources.

The second APK uses a synthetic counter for a local transfer and signer-continuity rehearsal only. Neither counter is reserved. No production identity, device installation, or publication takes place.
