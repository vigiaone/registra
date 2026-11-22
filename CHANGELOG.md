# Changelog

All notable changes to updates. Versions follow [SemVer](https://semver.org/); images are
published as `registry.gutocarvalho.net/images/updates:<version>-<build>`.

## 0.3.0 — 2026-11-20

- Ubuntu and Ubuntu Mono, the font of the Bolha UI theme (open/gcn/ui 0.2.0): `assets/fonts/` carries the synced woff2 files, `style.css` loads them and the CSP gains `font-src 'self'`. The system fonts stay as fallback.

## 0.2.1 — 2026-11-08

- The stylesheet and VISUAL.md now come from `open/gcn/ui` (synced copies, ui 0.1.0): one source for every app, checked by its `check.sh`. Adds tables in cards, pills by meaning and the legend.

## 0.2.0 — 2026-11-08

- The look of our apps ([VISUAL.md](VISUAL.md)): numeros's tokens and components, light and dark, system fonts, a header with the bubble, a hero, cards and pills, and the footer "version · source code · part of bolha.io". `UPDATES_FAMILY` picks the accent: `bolha` yellow or `gcn` red (and the "part of" link); `new.sh` sets it from the project's path.

## 0.1.0 — 2026-11-22

- First version: home page in Portuguese and English, release notes at `/release-notes` and
  `/release-notes.json`, health check at `/healthz`.
