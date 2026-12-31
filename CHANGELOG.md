# Changelog

All notable changes to registra (called updates up to 0.4). Versions follow
[SemVer](https://semver.org/); images are published as
`registry.gutocarvalho.net/images/registra:<version>-<build>`.

## 1.9.1 — 2026-12-31

### Changed
- "Report a problem" is quieter: a line of text with two links above the footer, no longer a box, and a plain button at
  the top. ui 0.9.0.

## 1.9.0 — 2026-12-30

### Added
- "Report a problem" in the header, and a block above the footer to report a problem or ask for a feature on
  [Relata](https://relata.gutocarvalho.net), where an e-mail address is enough. The sign-in page has them too.
  They are links with the app's name and version, and nothing is sent until a click. `feedback.show: false` takes them
  off and `feedback.url` names another Relata. `feedback.help` adds a line for whoever has a problem with their own
  account, with the address of your help desk.

### Changed
- The menu is in two lines, as in the central panel: API, release notes, RSS and language at the top; the sections
  on a line of their own below, which stays in sight while the page scrolls. "Report a problem" is at its end.
- goweb 0.56.0 and the family's ui 0.8.0.

## 1.8.0 — 2026-12-27

### Changed
- The label above the titles reads "vigia · registra", as in every module of the family.
- The Mastodon post's sections, the draft page and the sign-in messages no longer name the bolha: "Community
  updates", "Internal updates", "Community and internal updates" in the installation's `lang`. Your own titles go
  in `texts` (`post_bolha`, `post_gcn`, `post_both`).
- The footer links to the posting account only when `posting.account` names it; it always pointed to the bolha's.
- Left out of the file, `family` is now `gcn` (red, the look of the family); it was `bolha`.

## 1.7.0 — 2026-12-27

### Added
- `texts` in `registra.yaml`: the title, the introduction, the feeds' name and the names of the two
  families, in the installation's own words (decision 0013).

### Changed
- Without `texts`, the pages speak of the services in general: the title asks "What was updated?",
  and the families are called community and internal. The API's values stay `bolha`, `gcn` and
  `both`.

## 1.6.1 — 2026-12-27

### Changed
- The running version sits under the name at the top, aligned to its right end (open/base/ui 0.6.2).

## 1.6.0 — 2026-12-27

### Added
- The running version beside the name at the top of every page, and in the footer where registra runs
  (Kubernetes, Docker, Podman or directly on the machine).
- Administrators see a notice at the top when a new version is out. The panel looks it up once a day
  in the public repository and registry, and sends nothing about the installation;
  `updates.check: false` turns it off (goweb 0.41, its decision 0022).

### Fixed
- On a phone the links at the top wrap, instead of running off the screen.

## 1.5.0 — 2026-12-27

### Added
- With `vigia_central`, each report says where registra runs (Kubernetes, Docker, Podman or directly
  on the machine), which it finds out by itself (goweb 0.40).

### Changed
- The README says it: registra is made and tested for containers, and running the binary directly
  on a machine is not recommended.

## 1.4.1 — 2026-12-23

### Fixed
- The draft editor's live preview is the post that goes out: in plain text when
  `posting.markdown` is `false`, and with the closing hashtags, which it left out (and out of the
  character count).

## 1.4.0 — 2026-12-23

### Added
- `posting.markdown: false` writes the post as plain text, for an instance that does not render
  Markdown. Left out, the post is in Markdown as before.

### Changed
- The site's pages link to the Mastodon account, and mention it, only while posting to it is on. A
  round already posted keeps the link to its post.

## 1.3.0 — 2026-12-23

### Added
- The app can run more than one replica: with `REGISTRA_AUTH_DB` the draft tokens, ended sessions
  and failed sign-ins are in a database instead of files. What the files hold is taken in at the
  first start. Without the variable nothing changes.

### Changed
- A round someone else is changing at that moment answers "try again" after 5 seconds (409 `busy`
  in the API) instead of waiting for as long as it takes.

## 1.2.0 — 2026-12-22

### Added
- `/livez` and `/readyz`, for Kubernetes: the first says the process answers, the second that it
  can take requests (its database answers and it is not stopping). `/healthz` still answers 503 when the database is down.

### Fixed
- Stopping or updating the app no longer cuts the requests it was still answering.

## 1.1.0 — 2026-12-22

### Added
- **`/metrics` for Prometheus**, on a port of its own: `metrics.listen` in `registra.yaml` (e.g. `":9090"`), off
  when left out. It has the requests by route and the checks of `/api/v1/health`
  (`app_health_status`: 0 ok, 1 degraded, 2 down). It asks for no token, so publish it on
  127.0.0.1 only; the app's own port never has it.

### Changed
- The server logs one JSON object per line (`time`, `level`, `msg`, `app`, `version`) when the
  output is not a terminal; a panic and a failed start are level ERROR. The commands keep plain text.
- goweb 0.32.1 (its decision 0018), Go 1.27.

## 1.0.0 — 2026-12-22

### Breaking
- **The variables are `REGISTRA_*`** (they were `UPDATES_*`;
  [decision 0011](docs/decisions/0011-registra-prefix.md), go-app-template's 0004):
  `REGISTRA_LISTEN`, `REGISTRA_DATA_DIR`, `REGISTRA_CONFIG`, `REGISTRA_DB`, `REGISTRA_SECRET`,
  `REGISTRA_CLIENT_ID`, `REGISTRA_CLIENT_SECRET`, `REGISTRA_MASTODON_TOKEN`, and the ones your
  providers file names (`REGISTRA_LOGIN_CLIENT_ID`, `REGISTRA_LOGIN_CLIENT_SECRET` in the
  example). `VIGIA_CENTRAL_TOKEN` keeps its name.
- An `UPDATES_*` variable still set stops the start, the server's and the commands', with
  `UPDATES_X is no longer read: rename it to REGISTRA_X` (a former setting: the
  `registra.yaml` key that holds it), never its value. So does a providers file whose
  `client_id_env` or `client_secret_env` still names an `UPDATES_*` variable.
- `registra.env.example` is now `panel.env.example`; `auth.example.yaml` is new, the providers
  file to copy to `config/auth.yaml`. `docker-compose.yml` reads `panel.env`, mounts
  `./config:/config:ro` and sets `REGISTRA_CONFIG=/config/registra.yaml`.

### Not changed
- Sessions, draft tokens and data survive the upgrade: the cookies (`__Host-updates*`, signed
  as before), the `updates_` prefix of the draft tokens and `draft-tokens.json`,
  `sessions.json`, the provider ids, `updates.db`, the tables and migrations are what they were
  (`TestProductionIdentity`, written before the rename and unchanged by it). Nobody signs in again.
- `registra.yaml` needs no change: no key was renamed.

### Upgrading
- Do it in one stop: 0.12 does not read the new names and 1.0 refuses the old ones. Stop
   registra, rename, start the 1.0.0 image. Rollback is the reverse rename and the old image.
- With docker compose (this repository's install): `mv registra.env panel.env`, then
   `sed -i 's/^UPDATES_/REGISTRA_/' panel.env`, and take the new `docker-compose.yml`
   (`env_file: panel.env`, `REGISTRA_DB`, `REGISTRA_DATA_DIR`, `REGISTRA_CONFIG`). With a
   providers file: `sed -i 's/_env: UPDATES_/_env: REGISTRA_/' config/auth.yaml`.
- On a host laid out as go-app-template's 0004 says (`/etc/registra/`): `mv registra.env
   panel.env` and `mv conf config` (if the settings folder was `conf/`), then
   `sed -i 's/^UPDATES_/REGISTRA_/' panel.env db.env` and
   `sed -i 's/_env: UPDATES_/_env: REGISTRA_/' config/auth.yaml`; mount
   `/etc/registra/config:/config:ro` and pass `--env-file /etc/registra/panel.env --env-file
   /etc/registra/db.env`. Change the script that writes these files in the same change, or its
   next run writes the old names back.
- `registra.yaml` needs no change (`providers_file: /config/auth.yaml` stays).
- Start 1.0.0. The log says `registra 1.0.0-<build> listening on :8080`; a name left behind is
   listed in the refusal, and nothing else starts.

## 0.12.0 — 2026-12-21

### Breaking
- **Settings come only from `registra.yaml`; the environment holds secrets**
  ([decision 0010](docs/decisions/0010-settings-only-in-the-file.md)). The variables are no
  longer a fallback: a key the file leaves out takes its default. The server needs
  `UPDATES_CONFIG`. A former setting variable still in the environment (`UPDATES_BASE_URL`,
  `UPDATES_ROLES`, `UPDATES_TRUSTED_PROXIES`, `UPDATES_AUTH_CONFIG`, ...) stops the start with a
  message that names each variable and the key that replaces it (never its value). The
  environment keeps only `UPDATES_LISTEN`, `UPDATES_DATA_DIR`, `UPDATES_DB`, `UPDATES_CONFIG`,
  `UPDATES_SECRET`, `UPDATES_CLIENT_SECRET`, `UPDATES_MASTODON_TOKEN` and the variables a
  `*_env` key names (`vigia_central.token_env`, the providers file's `client_id_env` and
  `client_secret_env`).
- goweb's other sign-in variables (`UPDATES_AUTH`, `UPDATES_SESSION_TTL`,
  `UPDATES_GLOBAL_ADMINS`, `UPDATES_OIDC_*`) are refused too: say those things in the providers
  file (`sign_in.providers_file`).

### Added
- New `registra.yaml` keys for what was only a variable: `trusted_proxies`
  (`UPDATES_TRUSTED_PROXIES`), `sign_in.client_id` (`UPDATES_CLIENT_ID`; the secret stays in
  `UPDATES_CLIENT_SECRET`), `sign_in.providers_file` (`UPDATES_AUTH_CONFIG`; the provider ids in
  that file don't change), `sign_in.sessions_file` (`UPDATES_SESSIONS_FILE`) and `instance_name`
  (`UPDATES_INSTANCE_NAME`).
- `docker-compose.yml` mounts `./config` and sets `UPDATES_CONFIG=/config/registra.yaml`;
  `registra.env.example` lists only the secrets.

### Upgrading
1. Move every setting variable into `registra.yaml` (the README's Settings table maps each
   variable to its key). Start 0.12.0 once with the old environment if you are unsure: the
   refusal lists exactly what to move.
2. Remove those variables from the environment. Keep `UPDATES_CLIENT_ID` only if your providers
   file names it in `client_id_env`; otherwise move it to `sign_in.client_id`.
3. Signed in with `UPDATES_AUTH=oidc` (one OIDC provider from variables)? Write a providers
   file with that provider as `id: oidc` (the id the variables gave it, so sessions and token
   owners keep their keys) and name it in `sign_in.providers_file`.
4. Restart. `GET /api/v1/config` shows the keys the file sets.
5. A file with the new keys is refused by 0.11.x (unknown key), so write it together with the
   new image, not before.

## 0.11.3 — 2026-12-21

### Changed
- Reporting to vigia plugs in from `report.go`'s `init`, as the go-app-template's rule 12 says:
  its settings, queue table, sender and `report-all` all live there, and the rest of the code
  only calls hooks. Deleting `report.go`, `report_test.go` and the two marked lines leaves an
  app that vets, builds and runs without goweb/report (`TestBuildsWithoutReport`). What is queued and
  sent, the settings and their errors are unchanged.
- `config.example.yaml` sets `family: gcn`, the look of the whole vigia product (production
  already runs it). The default without the key is still `bolha`.

## 0.11.2 — 2026-12-21

### Fixed
- The server refuses to start with goweb's local accounts (`UPDATES_AUTH=local`, or a `local`
  provider in `UPDATES_AUTH_CONFIG`) and says so: registra has no way to create those accounts
  or end their tokens. Sign-in through Mastodon and OIDC is unchanged.
- Every draft form (create, save, publish, discard, retract) has its size capped before the
  sign-in's form check reads it; discarding a draft had no cap of its own.
- `registra security` prints its usage with the app's name.

### Changed
- The example settings file is now `config.example.yaml` (it was `examples/registra.yaml`);
  copy it to `registra.yaml`. A test checks it, and it shows the `vigia_central` keys.
- goweb 0.28.0 (the module moved to `open/base/goweb`; no change in behaviour).

## 0.11.1 — 2026-12-21

### Changed
- The repository moved to `open/vigia/registra` (the vigia family's group); the Go module path
  follows. No change in behaviour. The old address redirects.
## 0.11.0 — 2026-12-21

### Added
- The panel can take its current sign-in and the vigia sign-in together (`<PREFIX>_AUTH_CONFIG`,
  a YAML file with both providers): goweb 0.27.1 reads Zitadel's project roles from one
  organization only (`roles_org`, goweb decision 0017), so a role held in another organization
  opens nothing. It also brings goweb 0.26.0's fixes (from 0.25.0).
## 0.10.2 — 2026-12-20

### Security

- **Signing out now ends the session on the server.** Before, sign-out only cleared the
  cookie in your browser, and a copy of it kept working until it expired. The ended sessions
  are kept in `sessions.json` in `UPDATES_DATA_DIR` (`UPDATES_SESSIONS_FILE` to move it), so
  they stay ended after a restart.
- `registra token add` without `--days` now warns on stderr that the token never ends; the
  token alone still goes to stdout (goweb 0.25.0).

## 0.10.1 — 2026-12-20

### Fixed

- With no `UPDATES_LINK_DOMAINS`, an item address whose host a browser reads as an IP address
  (such as `127.1` or `0x7f000001`) is now refused too, like any other IP address.

## 0.10.0 — 2026-12-20

### Added
- **`UPDATES_LINK_DOMAINS`** (`link_domains` in `registra.yaml`): the domains an item's address
  may be on, each with its subdomains. Left out, any host name is accepted (never an IP
  address), so registra installs on any instance. Before, the list of the house's domains was
  fixed in the code: to keep refusing other addresses, set it.

### Changed
- `UPDATES_MASTODON_INSTANCE` has no default any more (it was `https://bolha.us`): set it when
  posting is on (`UPDATES_MASTODON_TOKEN`) or for `import-mastodon`; without it they stop with an
  error that says so.
- The README walks through installing it elsewhere: a `docker-compose.yml` with PostgreSQL, the
  Mastodon app and accounts, the tokens, and the API.

## 0.9.1 — 2026-12-20

### Changed
- The API page's look: the routes legend in its own card (it now explains "public" too),
  scopes and errors in color, and the examples colored like an editor. Copy still copies the
  plain text.

## 0.9.0 — 2026-12-20

### Added
- **API in the menu.** The page documents every route (how to call, scopes and errors, examples
  you copy, parameters), the same page as the other apps of the family. Reading needs no token;
  draft tokens still come from the command line.

## 0.8.1 — 2026-12-18

### Fixed
- goweb v0.13.0: the reporter no longer panics when the app stops in the middle of a send.

## 0.8.0 — 2026-12-18

### Added
- Optional reporting to a central platform: with `vigia_central` in `registra.yaml` (`url`,
  `token_env`), every round published, retracted or corrected is sent there, only outbound
  and only what the public pages show (never drafts, authors or retraction reasons). If the
  platform is away, the rounds wait in the database and go when it is back.
  `registra report-all` sends every public round again.

## 0.7.2 — 2026-12-18

### Security
- Search: at most 2 searches run at once, each within 3 seconds; past that the page and the API
  answer 503 with Retry-After (anyone may search, and a search scans every item's text).
- The round locks are forgotten once nobody holds or waits for them: made-up ids sent by a
  draft token no longer grow a map for the life of the process.
- Round ids take up to 4 digits (the 1000th id of a day was refused) and stop at 9999 a day
  (`too_many_rounds`, 429).

## 0.7.1 — 2026-12-18

### Security
- `UPDATES_TRUSTED_PROXIES`: the draft API's failure limit counts per client behind the proxy.
  Before, five bad tokens from anyone made every agent, good tokens included, get 429 for
  15 minutes, because they all arrived from the gateway's address.

### Changed
- The look is open/gcn/ui 0.3.0 (the Ubuntu font, served by the app; the period tabs).
- The header links the release notes ("Novidades"), as in the other apps of the family.

## 0.7.0 — 2026-12-17

### Added
- **Search** (`/search`, and `GET /api/v1/search`): find a version by app, version number or a
  word from the notes, narrowed by family, security fixes only and a period. Every word must
  appear; drafts never show.
- **registra.yaml**: the global settings (language, look, who signs in, how posts go out) in one
  file, named by `UPDATES_CONFIG`, read again every 30 seconds. The posting settings change at
  once; a file that does not load is refused and the last good one stays. Secrets stay in the
  environment. Without the file, everything works as before.
- `GET /api/v1/config`: the settings in force and the state of the file.
- A draft token can list, read, change (`PUT`) and discard (`DELETE`) its own drafts, and see what
  became of a round it sent (published, with its links). Publishing still takes a person.

## 0.6.0 — 2026-12-17

### Added
- PostgreSQL: `UPDATES_DB` takes a `postgres://` address (or a SQLite file, as before). Times
  are kept as real timestamps and the history reads the same on either database.
- `registra import-sqlite <file>` copies an existing SQLite database into an empty PostgreSQL
  one, checking the counts.

### Changed
- The **Drafts** link is in the header for everyone. Signed out, it leads to the sign-in and then
  back to the drafts, so whoever publishes finds the way in without knowing the address.
- The apps page picks each app's latest version the same way every time (newest round, then its
  first item of that app).

## 0.5.0 — 2026-12-16

### Changed
- **updates is now registra**, at registra.bolha.io (updates.bolha.io redirects there): the
  repository (open/bolha/registra), the Go module, the command (`registra`), the image
  (`images/registra`) and the name on the pages. The settings keep the `UPDATES_` prefix, and the
  database, cookies and draft tokens (`updates_...`) are unchanged.

### Added
- `UPDATES_FEED_ID_BASE`: the feed entry ids stay on the domain they started on, so feed readers
  do not show every round again after the move.

## 0.4.2 — 2026-12-16

### Changed
- The closing hashtags come from `UPDATES_POST_TAGS` (spaces or commas between them, checked
  at start) instead of being fixed in the code. Empty, the default: no hashtags. bolha.us sets
  `#bolhaverso`.

## 0.4.1 — 2026-12-16

### Changed
- Every post on @atualizacoes ends with the `#bolhaverso` tag, after the link to the round:
  the official accounts always carry the house tag.

## 0.4.0 — 2026-12-16

### Added
- **A documented API**: `openapi.yaml` (OpenAPI 3.1), served at `/api/v1/openapi.json`, in the
  same style as cve-watch and atualiza. Public reads of what the site shows:
  `GET /api/v1/rounds` (filter, paging, total), `/api/v1/rounds/{id}`, `/api/v1/apps`,
  `/api/v1/apps/{app}` and `/api/v1/health`.

### Changed
- Drafts move to `POST /api/v1/drafts`, for tokens with the `drafts:write` scope (the tokens
  made before keep working). `POST /api/drafts` still works until 0.5.0.
- API errors carry a short `message`; in `fields`, a field of the round itself has no `item`
  (it was `-1`).
- open/gcn/goweb 0.7.0 → 0.9.0.

## 0.3.0 — 2026-11-30

- New edit screen for drafts. Each item is one card that opens into its form, with the fields
  that go in the post apart from the ones only the site shows. Every label sits on its field.
- The preview follows what you type, next to the items. Unsaved changes block the publish
  buttons until you save. (Before, publishing with unsaved changes sent the old version.)
- A new item fills its identifier, family, address and previous version from the services
  already published. Items can be added one by one and a removal can be undone.
- Errors show at the field. An item marked for removal stays marked when the save is refused,
  and the error names the right item.
- The automatic level follows the versions when they change.
- Notes take several lines in the form; line breaks are saved as spaces.

## 0.2.1 — 2026-11-24

- Retract now needs a reason (3 to 200 characters) and the confirmation ticked: the button
  does not send the form without both, and the page explains what is missing. Before, a
  click without them did nothing and the message was easy to miss.

## 0.2.0 — 2026-11-24

- Retract a published round. Editors find the latest published rounds on the drafts page;
  opening one shows **Retract**, with an optional reason and a confirmation. The round leaves
  the site, the feeds and the app pages, and its post on @atualizacoes is deleted. If Mastodon
  does not delete the post, nothing changes and the button can be used again. Imported rounds,
  whose post belongs to the old account, only leave the site. A retracted round stays on the
  drafts page with who took it back, when and why. To fix a round, retract it and publish a
  new one.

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
