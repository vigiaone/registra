# registra

A release log for your services: every upgrade, with the old version, the new one and the reason.
The bolha's is at [registra.bolha.io](https://registra.bolha.io). Each batch of
upgrades is a **round**: the agent that did the work sends it as a draft, a person checks the
exact post and publishes it to the site and, in the same click, to the
official Mastodon account ([@atualizacoes](https://bolha.us/@atualizacoes), there). It is part of the vigia
stack, with monitora, rastreia and atualiza, and speaks the same API.

## Made for agents

> **The goal of registra is to be used by an agent, through the API.** The web panel is
> information for people. The API is for automation and, above all, for the agent that does the
> work with you.

1. **The agent reads** what was already updated (`GET /api/v1/apps`).
2. **It plans:** uses that history to write the plan of the next update.
3. **You approve** the plan, or change it.
4. **It carries out** the approved plan and hands in the round as a draft
   (`POST /api/v1/drafts`); you publish it.

A first request: *"Update Forgejo and hand in the round when it is done."*

The setup is ready to use in [open/vigia/agente](https://gitlab.gutocarvalho.net/open/vigia/agente): SSH keys, vault, work rules, a skill
and the [guide](https://gitlab.gutocarvalho.net/open/vigia/agente/-/blob/main/docs/guide.md) ([português](https://gitlab.gutocarvalho.net/open/vigia/agente/-/blob/main/docs/guide.pt.md)).

## Contents

- [Made for agents](#made-for-agents)
- [How it works](#how-it-works)
- [Install](#install)
- [API](#api)
- [Commands](#commands)
- [Architecture](#architecture)
- [Testing and security](#testing-and-security)
- [Development](#development)
- [Versions](#versions)
- [Metrics and logs](#metrics-and-logs)
- [License](#license)

## How it works

**Everyone** sees the published rounds, newest first and grouped by day, with filters (bolha,
gcn, security), a page per app with its whole history (`/apps/<app>`), a search (`/search`: words
from the app, versions and notes, by family, security fixes only, a period), and feeds
(`/feed.xml` Atom, `/feed.json` JSON Feed with the structured items). Pages are in Portuguese
and English.

**Agents** (the scripts or coding agents that do the upgrades) send each round to the API as a
draft, with a draft token made on the server. A token never publishes.

**The team** signs in with their Mastodon account; their role on the instance decides what they
can do. Viewers see the drafts; editors and admins edit them, create rounds on the web and
publish:

- **Publish to the site and Mastodon**: posts the previewed text on the official account and
  publishes the round. The text is the house format (`## Bolha Updates`, `## GCN Updates`, the
  address in a sub-item, the vaults without one), a link to the round and the hashtags of
  `posting.tags`. With `posting.markdown: false` the same post goes out as plain text, one line per
  item (`• Memos 1.0.0→1.1.0 · memos.gcn.sh`).
- **Publish to the site only**, or **Discard**.
- **Retract** a published round (listed under "Recently published" on the drafts page): it
  leaves every public page and feed and its post is deleted; the record stays on the drafts page
  with who, when and why ([0004](docs/decisions/0004-retract-published-rounds.md)).

The post goes out exactly as previewed: if the round changed after the page was opened, nothing
is posted and the page shows the new text.

## Install

> **Want the whole stack?** [instala](https://gitlab.gutocarvalho.net/open/vigia/instala) puts the central panel, the sign-in and the modules you
> choose on one machine with a few commands; this section installs registra on its own.

registra is made and tested for containers: Docker Compose, described here, or
[Kubernetes](#other-ways-to-run). Running it outside one is not recommended. It runs on any host with Docker. [`docker-compose.yml`](docker-compose.yml) brings
everything it needs: registra and PostgreSQL. There is no worker; the one container serves the
site, the API and the posting. Set aside half an hour; step 2 happens in the Mastodon web
interface.

### 1. What you need

- **A Mastodon instance where you are an admin**, at least 4.3 (sign-in uses the `profile`
  scope). The team signs in with their accounts there.
- **An account there for the posts** (e.g. `@releases`), if rounds should also go out as posts.
  Without it registra publishes to the site only.
- **An address behind HTTPS** for registra (e.g. `registra.example.org`). The sign-in cookie
  needs it.
- Nothing paid. The image is public; pulling it needs no account.

Know two things this app does its own way before you install it:
- The post is Markdown, sent as `text/markdown`. Instances that render it (glitch-soc forks) show
  headings and lists; a stock Mastodon shows the text as it is, `##` included.
- Each item's family is `bolha`, `gcn` or `both`, and the post's section titles follow from it
  (`toot.go`).

An item's address (`url`) may be any host name; to allow only your own domains, set
`link_domains` in `registra.yaml`.

```sh
git clone https://gitlab.gutocarvalho.net/open/vigia/registra.git && cd registra
cp .env.example .env                  # database passwords, image, port: read by docker compose
cp panel.env.example panel.env        # registra's secrets: filled in steps 2 and 3
mkdir -p config && cp config.example.yaml config/registra.yaml   # every other setting
# optional, for several providers or OIDC: cp auth.example.yaml config/auth.yaml
# and sign_in.providers_file: /config/auth.yaml in config/registra.yaml
```

Fill `.env`. Make each password with `openssl rand -hex 24`.

### 2. The Mastodon instance

All of this happens on the instance, signed in as an admin.

**a. The team's roles.** In *Administration → Roles*, the roles of the people who handle releases
(a stock instance has Owner, Admin and Moderator) are already there or you create them. Signing in
only reads the role's name, so a role needs no permission for registra. In `registra.yaml`,
`sign_in.roles` lists the roles that sign in, spelled exactly as the instance spells them, each
with its level:

| Level | Can |
|---|---|
| `admin`, `editor` | see, edit and create drafts, publish, retract |
| no level (viewer) | see the drafts and the recently published |

For example `roles: [Owner=admin, Admin=editor, Moderator]`. An account whose role is not
listed cannot sign in.

**b. The sign-in app.** Register it once (the answer has `client_id` and `client_secret`):

```sh
curl -F client_name=registra -F scopes=profile \
  -F redirect_uris=https://registra.example.org/auth/callback \
  https://example.social/api/v1/apps
```

Put the id in `sign_in.client_id` (with `sign_in.instance` and `base_url`, all in
`registra.yaml`) and the secret in `REGISTRA_CLIENT_SECRET` (`panel.env`). The token a
sign-in gets is used once, to read the role, and then revoked.

**c. The posting account** (optional). It gets the posts, and registra deletes a post when a
round is retracted:
1. Create the account as usual.
2. In its *Preferences → Profile*, mark it as a bot. It needs no role.
3. Signed in as that account, make an application in *Preferences → Development → New
   application* with only the scopes in the table below.
4. Open the application and copy "Your access token" to `REGISTRA_MASTODON_TOKEN`
   (`panel.env`), with the account's instance in `posting.instance` (`registra.yaml`; required
   with a token: registra won't start without it).

Set `posting.markdown: false` when the instance does not render Markdown (a stock Mastodon does
not), and `posting.max_chars` to the instance's post limit (500 on a stock Mastodon): a draft that
would make a longer post is refused.

| Token | Scopes | Account | For | Required |
|---|---|---|---|---|
| `sign_in.client_id` + `REGISTRA_CLIENT_SECRET` | `profile` | the sign-in app (no account) | the team's sign-in | yes |
| `REGISTRA_MASTODON_TOKEN` | `read:accounts read:statuses write:statuses` | the posting account | posting a round; deleting its post on retract; after an interrupted post, looking for it among the account's latest posts before posting again | no: empty means site only |
| draft token (`registra token add`, step 3) | `drafts:write` (registra's own) | none: kept by registra in `/data` | agents send, see, change and discard their own drafts | to use the draft API |
| `VIGIA_CENTRAL_TOKEN` (named by `vigia_central.token_env`) | the platform's | none | sending published rounds to a central platform | no |

**d. Test the tokens** before going on:

```sh
# the sign-in app: 200 and an access_token (401 invalid_client: wrong id or secret)
curl -s -w '\n%{http_code}\n' -F grant_type=client_credentials -F scope=profile \
  -F client_id="<sign_in.client_id>" -F client_secret="$REGISTRA_CLIENT_SECRET" \
  https://example.social/oauth/token
# the posting token: 200 and the posting account (401: wrong token)
curl -s -H "Authorization: Bearer $REGISTRA_MASTODON_TOKEN" \
  https://example.social/api/v1/accounts/verify_credentials
# read:statuses: 200 and its latest post, or [] (403: the scope is missing)
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $REGISTRA_MASTODON_TOKEN" \
  "https://example.social/api/v1/accounts/<id from the answer above>/statuses?limit=1"
```

`write:statuses` shows on the application's page; the first publish uses it.

### 3. Start

Fill in the rest of `panel.env` (`REGISTRA_SECRET` with `openssl rand -hex 32`) and of
`config/registra.yaml`, then:

```sh
docker compose up -d
docker compose logs registra   # "registra X listening on :8080 (posting on)"; "off" without a posting token
curl -s http://127.0.0.1:8080/healthz            # ok
curl -s http://127.0.0.1:8080/readyz     # "not ready" while the database is down
curl -s http://127.0.0.1:8080/api/v1/health      # "status": "ok", with the database check
```

PostgreSQL creates the `registra` database and its role on first boot (`contrib/initdb`), and
registra applies its own migrations at start. Point your HTTPS reverse proxy at `127.0.0.1:8080`
for `base_url`, and set `trusted_proxies` to the address it connects from, as the
container sees it (with the proxy on the same host, the compose network's gateway). Then:
1. Open the site, and `/api-docs` for the API.
2. Sign in with a team account (`/login`) and open `/drafts`.
3. Make the first draft token, for the agent that will send rounds. It is printed once: keep it
   in your vault.

```sh
docker compose exec registra /registra token add release-agent --days 365
curl -s -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/v1/drafts   # 200, "drafts": []
```

### Upgrading

The compose file runs `registry.gutocarvalho.net/images/registra:latest` unless `REGISTRA_IMAGE`
in `.env` says otherwise. In production pin the immutable `X.Y.Z-BUILD` tag of a release there
(see [CHANGELOG](CHANGELOG.md) and [Versions](#versions)); to upgrade, change it to the new
release and run `docker compose up -d` (with `latest`: `docker compose pull` first). registra migrates its own tables at start. To run a build of this
checkout instead, `docker build --build-arg BUILD=local -t registra:local .` and
`REGISTRA_IMAGE=registra:local`.

**From 0.12 to 1.0** the variables were renamed `UPDATES_*` → `REGISTRA_*` and
`registra.env` → `panel.env`; the providers file's `*_env` keys must name the new variables.
Sessions and draft tokens keep working. The exact steps are in the
[CHANGELOG](CHANGELOG.md#100--2026-12-22).

### Settings

**Every setting that is not a secret is in `registra.yaml`**
([example](config.example.yaml), commented; decisions
[0007](docs/decisions/0007-yaml-settings.md) and [0010](docs/decisions/0010-settings-only-in-the-file.md)),
named by `REGISTRA_CONFIG` (`docker-compose.yml` mounts `./config` and sets it). The server does
not start without it. Unknown keys are refused, so a secret pasted in the file is refused too.
The file is read again every 30 s: the posting settings change at once, the others on restart
(`GET /api/v1/config` lists them); a file that does not load is refused and the last good one
stays. The image is distroless, runs as nonroot (65532) with a read-only filesystem; `/data`
(`./data/registra`) holds the draft tokens.

**The environment holds only these** ([`panel.env.example`](panel.env.example);
`docker-compose.yml` builds the database address from [`.env`](.env.example)). A former setting
variable (`REGISTRA_BASE_URL`, `REGISTRA_ROLES`, `REGISTRA_TRUSTED_PROXIES`, ...) set there refuses
the start, naming the variable and the key that replaces it. So does every `UPDATES_*` name,
the prefix before 1.0.0 ([decision 0011](docs/decisions/0011-registra-prefix.md)): the message
names its `REGISTRA_*` replacement (`UPDATES_SECRET is no longer read: rename it to
REGISTRA_SECRET`), never its value, and a `*_env` key in the providers file that still names an
`UPDATES_*` variable is refused the same way. `VIGIA_CENTRAL_TOKEN` is shared by the family and
keeps its name.

| Variable | Default | Meaning |
|---|---|---|
| `REGISTRA_CONFIG` | | the path of `registra.yaml` (mount its directory: the file is replaced, not edited); required by the server |
| `REGISTRA_LISTEN` | `:8080` | address to listen on; the healthcheck follows it |
| `REGISTRA_DATA_DIR` | `data` (`/data` in the image) | the draft tokens, the sessions ended by sign-out, and the SQLite file when `REGISTRA_DB` is not set |
| `REGISTRA_DB` | `<REGISTRA_DATA_DIR>/updates.db` | the database: a `postgres://` DSN (set by the compose file) or a SQLite file |
| `REGISTRA_AUTH_DB` | | the draft tokens and the sessions ended by sign-out in a database instead of `REGISTRA_DATA_DIR`, for [several replicas](#several-replicas) |
| `REGISTRA_SECRET` | | signs the sign-in cookies, 32+ characters |
| `REGISTRA_CLIENT_SECRET` | | the sign-in app's secret (its id is `sign_in.client_id`) |
| `REGISTRA_MASTODON_TOKEN` | | the posting account's token; empty = posting off |
| the variables a `*_env` key names | | `vigia_central.token_env` (e.g. `VIGIA_CENTRAL_TOKEN`); `client_id_env` and `client_secret_env` in the providers file |

| `registra.yaml` key | Default | Meaning (its former variable, refused in the environment) |
|---|---|---|
| `base_url` | | the public URL, https (`REGISTRA_BASE_URL`); required by the server |
| `lang` | `pt` | language when the browser asks for neither pt nor en; the feeds' language (`REGISTRA_LANG`) |
| `family` | `gcn` | the look: `gcn` (red) or `bolha` (yellow) (`REGISTRA_FAMILY`) |
| `texts` | general texts | whose release log this is, in your own words: `texts.<pt or en>.<key>`, at most 400 characters each. Keys: `kicker`, `hero_a`, `hero_b` (the title, its second part in color), `lede`, `lede_post`, `meta_description`, `feed_title`, `feed_author`, the family names `fam_bolha`, `fam_gcn`, `fam_both`, `seg_bolha` and `seg_gcn` (on the draft's form), `legend_family`, and the titles of the post's sections `post_bolha`, `post_gcn`, `post_both` (always in the installation's `lang`) |
| `feed_id_base` | | base of the feed entry ids, when it must stay on an older domain (`REGISTRA_FEED_ID_BASE`) |
| `link_domains` | any | the only domains an item's address may be on, each with its subdomains; left out = any host name, never an IP address; read at start (`REGISTRA_LINK_DOMAINS`) |
| `trusted_proxies` | none | whose `X-Forwarded-For` the draft API's failure limit believes: the address the edge connects from, as the container sees it; without it every caller behind the proxy shares one address (`REGISTRA_TRUSTED_PROXIES`) |
| `sign_in.instance`, `sign_in.client_id`, `sign_in.roles` | | the Mastodon instance and app for sign-in, and the roles that sign in (`REGISTRA_INSTANCE`, `REGISTRA_CLIENT_ID`, `REGISTRA_ROLES`) |
| `sign_in.providers_file` | | goweb's providers file, instead of the three above: several providers, OIDC (`REGISTRA_AUTH_CONFIG`). Its ids name the owners of sessions and tokens: never change them |
| `sign_in.sessions_file` | `<REGISTRA_DATA_DIR>/sessions.json` | the sessions ended by sign-out, so a copied cookie stays refused after a restart (`REGISTRA_SESSIONS_FILE`) |
| `posting.instance` | | where the posting account lives (https); required with a token and for `import-mastodon` (`REGISTRA_MASTODON_INSTANCE`) |
| `posting.visibility` | `public` | `public`, `unlisted`, `private` or `direct` (`REGISTRA_POST_VISIBILITY`) |
| `posting.tags` | none | hashtags that close every post, such as `#releases` (`REGISTRA_POST_TAGS`) |
| `posting.max_chars` | `2400` | the instance's post limit, 500 on a stock Mastodon (`REGISTRA_MAX_CHARS`) |
| `posting.account` | | the posting account's name, without the instance: the footer links to it (`REGISTRA_POST_ACCOUNT`) |
| `posting.markdown` | `true` | `false` writes the post as plain text, for an instance that does not render Markdown, as a stock Mastodon (`REGISTRA_POST_MARKDOWN`) |
| `vigia_central.url`, `vigia_central.token_env`, `instance_name` | | optional: send the published rounds to a central platform (`REGISTRA_VIGIA_CENTRAL_URL`, `REGISTRA_VIGIA_CENTRAL_TOKEN_ENV`, `REGISTRA_INSTANCE_NAME`) |

goweb's other sign-in variables (`REGISTRA_AUTH`, `REGISTRA_SESSION_TTL`, `REGISTRA_GLOBAL_ADMINS`,
`REGISTRA_OIDC_*`, `REGISTRA_USERS_FILE`, `REGISTRA_TOTP_LEVEL`) are refused too: say those things
in the providers file (`auth.session_ttl`, `auth.global_admins`, a provider per entry). A single
OIDC provider that came from the variables keeps its sessions and token owners as `id: oidc`.

### Other ways to run

**Kubernetes.** [`deploy/k8s.yaml`](deploy/k8s.yaml) has registra in two replicas, with
their probes (`/livez`, `/readyz`), limits and a `PodDisruptionBudget`. Its first lines list the ConfigMap and the
Secrets it expects; you provide PostgreSQL and the route. The accounts and sessions are in the
database ([Several replicas](#several-replicas)), so no volume is needed.

#### Several replicas

registra can run more than once when `REGISTRA_DB` is PostgreSQL and nothing it needs is in its
folder. Give the sign-in data a role and a schema of its own and set `REGISTRA_AUTH_DB`:

```sql
CREATE ROLE registra_auth LOGIN PASSWORD '...';
GRANT CONNECT ON DATABASE registra TO registra_auth;
\c registra
CREATE SCHEMA auth AUTHORIZATION registra_auth;
ALTER ROLE registra_auth SET search_path = auth;
```

`REGISTRA_AUTH_DB=postgres://registra_auth:...@postgres:5432/registra?sslmode=disable`. Start one
first, with `REGISTRA_DATA_DIR` still mounted and the old one stopped: it takes in the tokens and
ended sessions it finds there, and from then on uses only the database. The files stay as they
were: going back to them brings back a token revoked since. A round is changed by one request at a
time, whichever replica it reaches; one replica at a time sends to the central platform.

**On SQLite.** Without `REGISTRA_DB` the container keeps everything in a SQLite file in
`REGISTRA_DATA_DIR` ([decision 0002](docs/decisions/0002-sqlite-rounds.md)): fine for a small
install; `registra import-sqlite` moves it to PostgreSQL later.

**Outside a container: not recommended.** registra is made and tested for containers, with Docker
Compose or Kubernetes. `go build -o registra .` gives a binary for development; as an installation
it is not tested, and the container's isolation (read-only, no privileges) is lost.

## API

The site's data and the draft inbox are in a JSON API under `/api/v1`, on goweb's API standard,
the same in every app of the vigia stack. Reads are public, like the site and its feeds; only
the draft routes take a token. **The contract is [`openapi.yaml`](openapi.yaml)** (OpenAPI 3.1),
also served at `GET /api/v1/openapi.json`; a test fails when a route and the document differ
([decision 0005](docs/decisions/0005-api-v1-openapi.md)).

### Getting a token

**API** in the menu (`/api-docs`) documents every route, with examples, for everyone. Here it is
documentation only: it makes no tokens. Draft tokens come from the command line on the server,
one per agent, printed once:

```sh
docker compose exec registra /registra token add release-agent --days 365
docker compose exec registra /registra token list
docker compose exec registra /registra token revoke <id>
```

Send it as `Authorization: Bearer updates_...`. A signed-in browser session never reaches the
draft API.

| Scope | Lets the token |
|---|---|
| `drafts:write` (every draft token) | create drafts; list, read, change and discard its own while they are drafts; read what became of its rounds. Any other round is 404 to it, and it never publishes or opens a page ([0003](docs/decisions/0003-draft-tokens-and-publishing.md), [0008](docs/decisions/0008-draft-token-own-drafts.md)) |

### Endpoints

| | |
|---|---|
| `GET /api/v1/openapi.json` | The contract (OpenAPI 3.1), public; `/api-docs` shows it for people |
| `GET /api/v1/health` | `app`, `version`, `status` (ok/degraded/down; 503 when down), `checks` (database, last round) |
| `GET /api/v1/rounds?filter=bolha\|gcn\|sec&limit=&offset=` | Published rounds, newest first, with `total` |
| `GET /api/v1/rounds/{id}` | One published round |
| `GET /api/v1/apps` | Every app with its latest version |
| `GET /api/v1/apps/{app}` | Every published version of one app |
| `GET /api/v1/search?q=&app=&family=&security=&from=&to=&limit=&offset=` | Matching published items, newest first, with `total` (the site's `/search`) |
| `GET /api/v1/config` | The settings in force (`link_domains` included) and the state of `registra.yaml` |
| `POST /api/v1/drafts` | `drafts:write`: hand in a round as a draft (fields below); `POST /api/drafts` (before 0.4.0) still works |
| `GET /api/v1/drafts` | `drafts:write`: this token's drafts still waiting (at most 20) |
| `GET /api/v1/drafts/{id}` | `drafts:write`: one of this token's rounds in any state (published: its links) |
| `PUT /api/v1/drafts/{id}` | `drafts:write`: replace its note and items (the same body), while it is a draft |
| `DELETE /api/v1/drafts/{id}` | `drafts:write`: discard it, while it is a draft |

Reads show what the site shows: published rounds only, never a draft or who published. Times are
RFC 3339 UTC.

A draft is `{"note", "note_en", "items": [...]}`. Fields per item: `app` (a slug that groups the
history), `name`, `component` (a part of a multi-part app), `family` (`bolha`, `gcn`, `both`),
`from`, `to`, `level` (`patch`, `minor`, `major`, `rebuild`; computed from the versions when left
out), `security`, `note`, `note_en`, `url` (the host, without `https://`; on `link_domains` when set),
`upstream` (https). The answer (201) has the round's `id`, its draft page (`url`) and the
`preview` of the post, with `chars` and `max`.

### Errors

Errors come as `{"error": "code", "message": "..."}` (goweb's standard body; programs read
`error`, the message is for people), plus `fields` when a body fails validation. Every successful
answer carries `version`; error bodies don't. An unknown path under `/api/` answers a JSON 404
(405 for a wrong method).

| Status | Code | |
|---|---|---|
| 400 | `bad_json`, `bad_parameter` | Body not one JSON object (unknown fields included), or a query parameter out of range |
| 401 | `unauthorized` | No token, a bad, revoked or expired one, or a browser session |
| 403 | `forbidden` | The token lacks `drafts:write` |
| 404 | `not_found` | No such published round or app, or a round this token did not create |
| 405 | `method_not_allowed` | The path exists with another method |
| 409 | `not_a_draft` | The round is no longer a draft (`status` says what it is) |
| 422 | `invalid`, `too_long` | A field is wrong (`fields`, `item` counts from 0; a `url` off `link_domains` is `invalid`), or the post would pass `posting.max_chars` (`chars`, `max`) |
| 429 | `too_many_drafts`, `too_many_rounds`, `too_many_attempts` | 20 drafts already waiting for this token, the day's round ids used up, or repeated bad tokens from one address |
| 500 | `internal` | Logged by registra; the answer carries no detail |
| 503 | | `/api/v1/health` with a check down |

### Examples

```sh
API=https://registra.example.org/api/v1
TOKEN=updates_...           # from registra token add, kept in your vault

curl -s "$API/rounds?filter=sec&limit=5"
curl -s "$API/apps/forgejo"
curl -s "$API/search?q=forgejo&security=true"

# hand in a round as a draft; a person publishes it on the site
curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$API/drafts" \
  -d '{"items":[{"app":"forgejo","name":"Forgejo","family":"bolha","from":"13.0.1","to":"13.0.2",
       "security":true,"note":"Fixes a flaw in the web UI.",
       "upstream":"https://codeberg.org/forgejo/forgejo/releases/tag/v13.0.2"}]}'

# what became of it: draft, published (with public_url), discarded or retracted
curl -s -H "Authorization: Bearer $TOKEN" "$API/drafts/2026-12-20-01"

# discard it while it is a draft
curl -s -X DELETE -H "Authorization: Bearer $TOKEN" "$API/drafts/2026-12-20-01"
```

## Commands

The binary also runs one-off commands, with the same settings (`docker compose exec registra
/registra <command>`):

| Command | Does |
|---|---|
| `token add <name> [--days N]`, `token list`, `token revoke <id>` | draft tokens ([API](#getting-a-token)) |
| `import-mastodon [-dry-run] [-accounts a,b]` | imports the "Updates" posts already on Mastodon into rounds (the house format only; posts nothing). `-accounts` defaults to bolha's (`updates,atualizacoes`): set yours |
| `security <round-id> <app> on\|off` | corrects the security mark of a published item |
| `import-sqlite <updates.db>` | copies a SQLite database into an empty PostgreSQL one (`REGISTRA_DB`), once |
| `report-all` | queues every published round for the central platform (the first time, or after it lost them) |

## Architecture

**Why it exists.** The @atualizacoes posts are the log people follow, but a post cannot be
filtered, holds no structure (security fix? which app? since when?) and its format depended on
whoever wrote it. Here the data is structured and the post is generated from it.

**How it works.**

1. At the end of an upgrade, the agent sends the round to `POST /api/v1/drafts` with a draft
   token. It is checked and stored as a draft ([decision 0003](docs/decisions/0003-draft-tokens-and-publishing.md)).
2. An editor opens `/drafts/<id>`, edits if needed, and publishes. The round is locked, read
   again, compared with the preview's hash and posted with the round id as idempotency key. If
   the answer is lost, the round stays locked and the retry looks for its link on the account
   before posting.
3. The public pages and feeds read only published rounds from the database, PostgreSQL or
   SQLite ([decisions 0002](docs/decisions/0002-sqlite-rounds.md) and
   [0006](docs/decisions/0006-postgresql.md)).

Sign-in, CSRF and the tokens come from the `goweb` module; the look from `open/base/ui`.

## Testing and security

**Every pipeline.** GitLab CI ([`.gitlab-ci.yml`](.gitlab-ci.yml), plus the shared security
stage from `open/base/ci-templates`, file `security.yml`) runs on every push to `main` and on
merge requests. The image is built and published only from `main`.

- Blocking: `go vet`, a `gofmt` check and the test suite; `govulncheck`; `betterleaks`
  (secrets); `trivy` (critical vulnerabilities with a fix, secrets, misconfigurations).
- Informative: `gosec`, `semgrep`, `hadolint`, `yamllint`, `poutine`.

**The test suite** runs the real routes and templates against a fake bolha.us (sign-in, posting
and timelines):

- the post's text equals the three posts published on 2026-11-22, byte for byte;
- validation of everything a post carries (mentions, hashtags, Markdown, numbered lists,
  lookalike letters, line breaks, versions, hosts outside `link_domains`, https links, the vaults'
  rule, limits), and the cap of open drafts per token;
- drafts, interrupted posts, discarded and retracted rounds never appear on a public page or feed;
- retracting: CSRF and confirmation required, viewers and drafts refused; the post is deleted
  before the round leaves the site, a failed delete changes nothing, a post already gone (404)
  counts as deleted, and rounds without a post of ours (site only, imported) call nobody; a
  0.1.0 database gains the new columns on start;
- the API refuses a request without a token, a browser session, a bad token, unknown fields
  and a post over the instance's limit; a token never publishes or opens a page;
- publishing: CSRF from another site refused, a stale preview posts nothing, five clicks at
  once post once (the test fails without the per-round lock); a refusal (4xx) makes the round editable again, while a timeout or 5xx
  keeps it locked and the retry first looks for the round's link on the account (so an answer
  lost after the post went out does not post twice); viewers cannot publish; posting off
  publishes to the site only;
- the import reads the 35 real posts in their four HTML shapes, marks rounds whose note talks
  about a flaw as security fixes, keeps unparsed lines out of the apps list, is idempotent and
  never posts;
- the template's rules: security headers everywhere, nothing inline, both languages, panics
  contained, the healthcheck, config validation.

**Reviews.** 2026-11-22: design reviewed before coding (draft tokens vs goweb's read-only
tokens, post-once, preview binding), then an independent code review (bolha-sec layers 1+2):
one medium finding (concurrent publish could post twice) and four low ones (preview hash only
over the text, no cap on drafts per token, foreign domains and lookalike letters accepted,
link match by prefix), all fixed with tests. No pentest (layer 3) yet.

**What is inside: the SBOM.** Each image carries the list of the packages and Go modules in it (SPDX), one per
platform, attached in the registry. To read it without pulling the image:

```sh
docker buildx imagetools inspect registry.gutocarvalho.net/images/registra:latest \
  --format '{{json (index .SBOM "linux/amd64").SPDX}}' > registra.spdx.json
```

`trivy sbom registra.spdx.json` lists the vulnerabilities known today in the Go modules. For the packages of the base
image too, scan the image itself: `trivy image registry.gutocarvalho.net/images/registra:latest`.

**Reporting a vulnerability.** Write to contato@gutocarvalho.net. Please don't open a public
issue for it.

## Development

```sh
go test -p 1 ./...                                                  # SQLite
GOWEB_TEST_BACKEND=postgres GOWEB_TEST_POSTGRES='postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable' go test -p 1 ./...
```

CI runs both. [`AGENTS.md`](AGENTS.md) is the guide for changing registra, by hand or with a
coding agent: the commands, a map of the code and the rules a change must keep, with the tests
that guard each one; [docs/decisions/](docs/decisions/) says why the expensive choices were made.

Before opening a merge request, run `scripts/pre-pr.sh`: it runs every check of the pipeline
locally, with only Docker and git. [CONTRIBUTING.md](CONTRIBUTING.md) has the rest.

## Versions

`X.Y.Z-BUILD`: `X.Y.Z` in `VERSION`, `BUILD` the pipeline number, shown in the footer and in
`/release-notes.json`. The image is `registry.gutocarvalho.net/images/registra:X.Y.Z-BUILD`
(public; also tagged `X.Y.Z` and `latest`); pin the `X.Y.Z-BUILD` tag in production. What changed
in each one: [CHANGELOG](CHANGELOG.md), also at `/release-notes`.

The panel shows the running version at the top and, in the footer, where it runs. Once a day it looks
up the latest one in the public repository and registry and tells the administrators, on the page,
when there is a new version. Nothing about the installation is sent; `updates.check: false` in
`registra.yaml` turns it off.

## Metrics and logs

The pages link to [Relata](https://relata.gutocarvalho.net), to report a problem or ask for a feature: plain links with
the app's name and version, and nothing is sent until a click. `feedback.show: false` takes them off, `feedback.url` names
another Relata.
`feedback.help` adds a line for whoever has a problem with their own account: the address of your help desk.

With `metrics.listen` set in `registra.yaml` (`127.0.0.1:9090`; in a container `":9090"`), the server answers `GET /metrics` on that port, in the Prometheus text
format: `http_requests_total` and `http_request_duration_seconds` by route pattern,
`app_health_status` (each check of `/api/v1/health`: 0 ok, 1 degraded, 2 down),
`app_health_last_ok_timestamp_seconds`, `app_info`. It asks for no token: publish the port on
127.0.0.1 only and never forward it from the reverse proxy.

The log is one JSON object per line on stderr, plain text on a terminal.

## License

MIT. See [LICENSE](LICENSE).
