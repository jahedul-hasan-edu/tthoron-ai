# Tthoron AI brand assets (masters)

## logo/ — the logo, from the "Stacked lockup" splash design
- `mark.svg`: amber spark on a dark disc (120 grid).
- `wordmark-light.svg` (cream ink, for dark backgrounds), `wordmark-dark.svg` (night ink).
- `lockup-stacked.svg`: mark over wordmark on the night background, as on the splash.

All vector, so they scale to any size. The wordmark is outlined from Space Grotesk Bold
(`fonts/`, OFL), so nothing needs the font installed.

Colors: accent `#FFB020`, ink `#F4F2EC`, night `#0D1117`, disc `#1A1F2B`, track `#232A36`.

## app-icon/ — the launcher / store / favicon icon only
- `app-icon-1024.png` (original artwork), `app-icon-512.png` (Play Store), `app-icon.svg` (vector trace).
- Used by: Android launcher (`android/app/src/main/res/drawable/ic_launcher_*.xml`), web favicon
  (`web/public/favicon.svg`, `apple-touch-icon.png`). Not used inside the app.

## Regenerating
`python -I brand/build_logo.py` (needs fontTools, uharfbuzz) rewrites `logo/*.svg` and
`android/core/designsystem/.../brand/BrandGeometry.kt`. Then copy `logo/mark.svg` to
`web/public/logo-mark.svg`.

Where the logo is used: Android splash (`TthoronSplash`), sign-in, empty chat
(`TthoronMark`, `TthoronWordmark`); web header, sign-in and chat (`.knot`).
