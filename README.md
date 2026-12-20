# registra

The bolha's release log, at [registra.bolha.io](https://registra.bolha.io): every upgrade of the
bolha and gcn services, with the old version, the new one and the reason. Each batch of
upgrades is a **round**: the agent that did the work sends it as a draft, a person checks the
exact post and publishes it to the site and, in the same click, to the
[@atualizacoes](https://bolha.us/@atualizacoes) account on bolha.us.

## Contents

- [Using it](#using-it)
- [Sending a draft (API)](#sending-a-draft-api)
- [Testing and security](#testing-and-security)
- [Architecture](#architecture)
- [Install](#install)
- [Versions](#versions)
- [Development](#development)
- [License](#license)

## Using it

**Everyone** sees the published rounds, newest first and grouped by day, with filters (bolha,
gcn, security), a page per app with its whole history (`/apps/<app>`), a search (`/search`: words
from the app, versions and notes, by family, security fixes only, a period), and feeds
(`/feed.xml` Atom, `/feed.json` JSON Feed with the structured items). Pages are in Portuguese
and English.

**People of the bolha team** sign in with their bolha.us account. Viewers (Sábios, Protetores)
see the drafts; editors (Magos) and admins (Fundador) edit them, create rounds on the web and
publish:

- **Publish to the site and Mastodon**: posts the previewed text on @atualizacoes and publishes
  the round. The text is the house format (`## Bolha Updates`, `## GCN Updates`, the address in
  a sub-item, the vaults without one), a link to the round and the hashtags of `UPDATES_POST_TAGS`.
- **Publish to the site only**, or **Discard**.
- **Retract** a published round (listed under "Recently published" on the drafts page): it
  leaves every public page and feed and its @atualizacoes post is deleted; the record stays on
  the drafts page with who, when and why ([0004](docs/decisions/0004-retract-published-rounds.md)).

The post goes out exactly as previewed: if the round changed after the page was opened, nothing
is posted and the page shows the new text.

## API

Every app of the vigia family (monitora, rastreia, atualiza, registra) speaks the same JSON API style, from
open/gcn/goweb's `api` package. **The contract is [`openapi.yaml`](openapi.yaml)** (OpenAPI 3.1),
also served at `GET /api/v1/openapi.json`; a test fails when a route and the document differ
([decision 0005](docs/decisions/0005-api-v1-openapi.md)).
**API** in the menu (`/api-docs`) documents every route, with examples, for everyone; it makes
no tokens here (reads are public, draft tokens come from the command line).

| Route | Who | Returns |
|---|---|---|
| `GET /api/v1/rounds?filter=bolha\|gcn\|sec&limit=&offset=` | public | published rounds, newest first, with `total` |
| `GET /api/v1/rounds/{id}` | public | one published round |
| `GET /api/v1/apps` | public | every app with its latest version |
| `GET /api/v1/apps/{app}` | public | every published version of one app |
| `GET /api/v1/search?q=&app=&family=&security=&from=&to=&limit=&offset=` | public | matching published items, newest first, with `total` (the site's `/search`) |
| `GET /api/v1/config` | public | the settings in force and the state of `registra.yaml` |
| `GET /api/v1/health` | public | `app`, `version`, `status` (ok/degraded/down), `checks` |
| `POST /api/v1/drafts` | token with `drafts:write` | creates a draft (below) |
| `GET /api/v1/drafts`, `GET /api/v1/drafts/{id}` | the same token | its own drafts; one of its rounds in any state (published: its links) |
| `PUT /api/v1/drafts/{id}`, `DELETE /api/v1/drafts/{id}` | the same token | changes or discards its own draft, while it is a draft |

Reads show what the site shows: published rounds only, never a draft or who published.
Errors are `{"error": "<code>", "message": "...", "fields": [...]}`; times are RFC 3339 UTC.

## Sending a draft (API)

```sh
curl -sS https://registra.bolha.io/api/v1/drafts \
  -H "Authorization: Bearer $UPDATES_DRAFT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"26.11.1","to":"26.11.2",
       "url":"memos.gutocarvalho.net"},
      {"app":"psono-server","name":"Cofre GCN","component":"API/backend","family":"gcn",
       "from":"7.5.11","to":"7.5.12","security":true,
       "note":"Corrige leitura indevida ao mover links.","upstream":"https://gitlab.com/psono/psono-server/-/tags/v7.5.12"}]}'
```

The answer (201) has the round's `id`, its draft page and the `preview` of the post. Fields
per item: `app` (a slug that groups the history), `name`, `component` (a part of a multi-part
app), `family` (`bolha`, `gcn`, `both`), `from`, `to`, `level` (`patch`, `minor`, `major`,
`rebuild`; computed from the versions when left out), `security`, `note`, `note_en`, `url`
(the host, without `https://`), `upstream` (https). A refusal (422) lists the fields to fix
(`item` counts from 0). A draft token holds the `drafts:write` scope: it creates drafts and
sees, changes (`PUT`, the same body) and discards (`DELETE`) its own, while they are drafts; any
other round is 404 to it. It never publishes or opens a page
([0003](docs/decisions/0003-draft-tokens-and-publishing.md), [0008](docs/decisions/0008-draft-token-own-drafts.md)).
`POST /api/drafts` (before 0.4.0) still works. Tokens:
`registra token add <name> [--days N]`, `registra token list`, `registra token revoke <id>`.

## Testing and security

**Every pipeline.** GitLab CI ([`.gitlab-ci.yml`](.gitlab-ci.yml), plus the shared security
stage from `open/gcn/ci-templates`, file `security.yml`) runs on every push to `main` and on
merge requests. The image is built and published only from `main`.

- Blocking: `go vet`, a `gofmt` check and the test suite; `govulncheck`; `betterleaks`
  (secrets); `trivy` (critical vulnerabilities with a fix, secrets, misconfigurations).
- Informative: `gosec`, `semgrep`, `hadolint`, `yamllint`, `poutine`.

**The test suite** runs the real routes and templates against a fake bolha.us (sign-in, posting
and timelines):

- the post's text equals the three posts published on 2026-11-22, byte for byte;
- validation of everything a post carries (mentions, hashtags, Markdown, numbered lists,
  lookalike letters, line breaks, versions, hosts outside the house, https links, the vaults'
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

**Reporting a vulnerability.** Write to contato@gutocarvalho.net. Please don't open a public
issue for it.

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

Sign-in, CSRF and the tokens come from the `goweb` module; the look from `open/gcn/ui`.

## Install

### Docker image

Public: pulling needs no account. The image is
[`registry.gutocarvalho.net/images/registra`](https://gitlab.gutocarvalho.net/images/registra/container_registry).
Each build is tagged `X.Y.Z-BUILD` (immutable: pin this one), `X.Y.Z` and `latest`; the
versions are in the [CHANGELOG](CHANGELOG.md).

```sh
docker pull registry.gutocarvalho.net/images/registra:latest
```

```sh
cp .env.example .env    # fill in the secret, the Mastodon app and (later) the account token
docker compose up -d
docker exec -it registra /registra token add claude --days 365
docker exec -it registra /registra import-mastodon -dry-run   # then without -dry-run
docker exec -it registra /registra security <round-id> <app> on   # an imported fix that did not say so
docker exec -it registra /registra import-sqlite /data/updates.db  # once, from SQLite into an empty PostgreSQL
```

It listens on 127.0.0.1:8080; put it behind your reverse proxy with HTTPS. The rounds live in
PostgreSQL (`UPDATES_DB`) or in a SQLite file; the draft tokens in `UPDATES_DATA_DIR` (`/data` in
the image).

**Settings.** The global settings go in `registra.yaml`
([example](examples/registra.yaml), [decision 0007](docs/decisions/0007-yaml-settings.md)), named
by `UPDATES_CONFIG`; each key stands for one variable below and wins over it. Secrets and where the
process runs stay in the environment. The file is read again every 30 s: the posting settings
change at once, the others on restart (`GET /api/v1/config` lists them); a file that does not load
is refused and the last good one stays. Without the file the variables do it all:

| Variable | Default | Meaning |
|---|---|---|
| `UPDATES_CONFIG` | | the path of `registra.yaml` (mount its directory: the file is replaced, not edited) |
| `UPDATES_LISTEN` | `:8080` | address to listen on; the healthcheck follows it |
| `UPDATES_LANG` | `pt` | language when the browser asks for neither pt nor en; the feeds' language |
| `UPDATES_FAMILY` | `bolha` | the look: `bolha` (yellow) or `gcn` (red) |
| `UPDATES_DATA_DIR` | `data` | the draft tokens, and the SQLite file when `UPDATES_DB` is not set |
| `UPDATES_DB` | `<UPDATES_DATA_DIR>/updates.db` | the database: a `postgres://` DSN or a SQLite file |
| `UPDATES_BASE_URL`, `UPDATES_SECRET` | | sign-in (goweb): public URL, 32+ character secret |
| `UPDATES_INSTANCE`, `UPDATES_CLIENT_ID`, `UPDATES_CLIENT_SECRET`, `UPDATES_ROLES` | | the Mastodon app for sign-in and the roles that sign in |
| `UPDATES_MASTODON_INSTANCE` | `https://bolha.us` | where the official account lives |
| `UPDATES_MASTODON_TOKEN` | | the official account's token; empty = posting off |
| `UPDATES_POST_VISIBILITY` | `public` | `public`, `unlisted`, `private` or `direct` |
| `UPDATES_FEED_ID_BASE` | | base of the feed entry ids, when it must stay on an older domain (here `https://updates.bolha.io`) |
| `UPDATES_POST_TAGS` | | hashtags that close every post, such as `#bolhaverso`; empty = none |
| `UPDATES_MAX_CHARS` | `2400` | the instance's post limit |
| `UPDATES_TRUSTED_PROXIES` | empty | whose `X-Forwarded-For` the draft API's failure limit believes: the address the edge connects from, as the container sees it (without it every caller behind the proxy shares one address) |

## Versions

`VERSION` holds `X.Y.Z`; CI adds the pipeline number (`X.Y.Z-BUILD`), shown in the footer and
in `/release-notes.json`. Images: `registry.gutocarvalho.net/images/registra:X.Y.Z-BUILD`
(immutable, the one to deploy), `X.Y.Z` and `latest`. What changed: [CHANGELOG.md](CHANGELOG.md),
also at `/release-notes`.

## Development

See [AGENTS.md](AGENTS.md) for the commands, the map of the code and the rules a change must keep,
and [docs/decisions/](docs/decisions/) for why the expensive choices were made.

## License

AGPL-3.0-or-later. See [LICENSE](LICENSE).
