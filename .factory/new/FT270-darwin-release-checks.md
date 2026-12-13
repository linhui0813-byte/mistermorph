# Fix macOS Keychain vet and portable installer checks

## factory · 2026-12-13 20:57

The owner asked for a separate fix for the pre-existing Go checks that blocked FT268. Restore the required checks on the custom release base without changing WeCom, the release checks, user settings or the permissions of existing installations. Keep the previously reviewed item separate.
