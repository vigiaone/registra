# Changelog

All notable changes to updates. Versions follow [SemVer](https://semver.org/); images are
published as `registry.gutocarvalho.net/images/updates:<version>-<build>`.

## 0.1.0 — 2026-11-22

- First version of the bolha's release log at updates.bolha.io: rounds of upgrades grouped by
  day, with the family (bolha, gcn or both), the size of each version jump and the security
  fixes; filters, a page per app with its whole history, and Atom and JSON feeds.
- Drafts come from the agents through `POST /api/drafts` with a draft token, or from the web.
  People from bolha.us (Fundador and Magos) edit them, see the exact post and publish to the
  site, or to the site and the @atualizacoes account in one click. Posting stays off until a
  token for the account is configured.
- `updates import-mastodon` brings in the "Updates" posts already on @updates and
  @atualizacoes (from 2026-10-19), keyed by post, so running it again adds only new ones;
  `updates security <round> <app> on|off` corrects the security mark of an imported item.
