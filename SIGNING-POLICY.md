# Signing Policy Notice

This document is inherited from upstream [Bettbox](https://github.com/appshubcc/Bettbox).

- **Current Gobox release scope**: Automated releases in this repository currently build and publish **Android `arm64-v8a` APK** artifacts only (`.github/workflows/build.yaml`).
- **No SignPath / Windows OV signing**: Gobox does **not** currently distribute SignPath-audited or OV-signed Windows executables, and upstream SignPath statements do not apply to builds from this fork.
- **Android signing**: See `.github/workflows/build.yaml` and `android/app/build.gradle.kts` for the active Android signing configuration. Configure controlled GitHub Actions secrets (`KEYSTORE`, `KEY_ALIAS`, `STORE_PASSWORD`, `KEY_PASSWORD`) before hardening release signing.
