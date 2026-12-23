# AGENTS.md — registra (formerly updates: the variables are REGISTRA_* since 1.0.0, the identities keep the old name)

registra (this repository, `open/vigia/registra`; registra.bolha.io) is the bolha's release log:
every upgrade of the bolha and gcn services, with the old version, the new one and the reason.
Each batch of upgrades is a **round**: the agent that did the work sends it as a draft through the
API, a person checks the exact post and publishes it to the site and, in the same click, to the
@atualizacoes account on bolha.us. One Go binary on
[goweb](https://gitlab.gutocarvalho.net/open/base/goweb): public pages, feeds and a public read
API, draft pages behind sign-in, PostgreSQL or SQLite, no worker. The standard it follows is
[open/base/go-app-template](https://gitlab.gutocarvalho.net/open/base/go-app-template); where
registra differs, the rule below says so and names the decision.

Before a merge request, run `scripts/pre-pr.sh` (the pipeline's gates, locally, in Docker) and follow
[CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

```sh
gofmt -l .                  # must print nothing
go vet ./...
go test -p 1 ./...          # SQLite, what CI runs first
CGO_ENABLED=1 go test -p 1 -race -shuffle=on ./...   # what CI's go:race job runs (ci-templates go-test.yml)
# the same on PostgreSQL (CI runs both, decision 0006); locally, a throwaway server:
#   docker run -d --rm --name pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55432:5432 postgres:17-alpine
GOWEB_TEST_BACKEND=postgres GOWEB_TEST_POSTGRES='postgres://postgres@127.0.0.1:55432/postgres?sslmode=disable' go test -p 1 ./...
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 && "$(go env GOPATH)/bin/govulncheck" ./...
scripts/pre-pr.sh           # every CI gate, locally (Docker only); --quick while iterating
docker build --build-arg BUILD=local -t registra:local .
```

Run it: copy `config.example.yaml` to `registra.yaml`, then `REGISTRA_CONFIG=registra.yaml
REGISTRA_SECRET=... REGISTRA_CLIENT_SECRET=... go run .` and open http://127.0.0.1:8080. Settings
are only in `registra.yaml`; the environment holds where it runs and the secrets
(`panel.env.example`, decision 0010; the providers file: `auth.example.yaml`). The one-off commands (`token`,
`import-mastodon`, `security`, `import-sqlite`, `report-all`) are in the README's Commands.

## Map

| File | What it holds |
|---|---|
| `main.go` | `loadConfigFrom` (the settings by variable name, through `fileSettings.over`), the sign-in (`noLocalAccounts`), commands (`token`, `import-mastodon`, `security`, `import-sqlite`), `-healthcheck`, the HTTP server with its timeouts, the config reloader goroutine (decision 0009); the optional parts' hooks (`configLoads`, `serveStarts`, `commandStores`, `commands`) |
| `model.go` | `Round` and `Item`, `validate` (everything a post carries), `levelOf` |
| `toot.go` | the post's text (`toot`) and the preview hash |
| `store.go` | PostgreSQL or SQLite (goweb pgkit/sqlitekit, decision 0006): rounds, items, the status transitions, public queries; `rdb`/`rtx`, `s.at` and `dbTime`; `pgSchema` then confkit's migrations, then the optional parts' (`optionalPG`/`optionalSQLite`); each public change goes to `queueRound` when an optional part set it |
| `config_file.go` | `registra.yaml` (decisions 0007, 0010): keys → `REGISTRA_*` names (`fileKeys`, `fileConfig`, the optional parts' `fileParses`), settings from the file only (`over`), the env refusal (`checkEnv`, `noFileKey`, `envNames`/`envKeys`), the old `UPDATES_*` names refused (`checkOldNames`, `checkOldEnvKeys`; decision 0011), reload (`liveKeys`), `GET /api/v1/config` |
| `search.go` | `/search` and `GET /api/v1/search`: the query, the SQL (both databases), the page |
| `api_drafts.go` | a draft token's own drafts: `GET`/`PUT`/`DELETE /api/v1/drafts[/{id}]` (decision 0008) |
| `report.go` | reporting to vigia (goweb `report`), all of it, plugged in from its `init`: the settings (`reportConfig`, `reportFileKeys`, `vigia_central.*` and `instance_name` in `fileKeys`), the queue table, `newReporter` and the server's sender, `reportRound` (the store's `queueRound`), `reportAll` and the `report-all` command |
| `importdb.go` | `import-sqlite`: a SQLite file into an empty PostgreSQL database |
| `testdb_test.go` | `testDB`: each test's database, SQLite or (with `GOWEB_TEST_BACKEND=postgres`) a throwaway PostgreSQL one |
| `server.go` | routes, security headers, cache rules, panic recovery, rendering, `/api-docs` |
| `pages.go` | public pages and the draft pages (edit, publish, discard, retract) |
| `api.go` | the API on goweb's `api.Router`: public reads (rounds, apps, search, config, health) and the draft routes (`RequireScope` drafts:write; `POST /api/drafts` alias kept) |
| `metrics_test.go` | `/metrics` (goweb `metrics`, its decision 0018): only on the `metrics.listen` listener, never on the app's port; labels are route patterns and check names, never a path. `newMetrics` and `health` are beside the health route; `logkit.Init` in the server modes makes the log JSON |
| `apidocs_test.go`, `templates/apidocs.html` | `/api-docs`, the menu's API page: goweb `apidocs`, documentation only (`handleAPIDocs` in `server.go`) |
| `openapi.yaml` | the API's contract (OpenAPI 3.1), embedded and served at `/api/v1/openapi.json`; `TestAPIContract` holds it against the routes: change both together |
| `feeds.go` | Atom and JSON Feed |
| `mastodon.go` | posting to the official account and reading timelines |
| `importer.go` | the "Updates" posts already on Mastodon → rounds |
| `i18n.go` | every text in pt and en; language choice; template helpers |
| `version.go` | version `X.Y.Z-BUILD` from `VERSION` + CI build number; releases from `CHANGELOG.md` |
| `internal/relnotes/` | copy of open/gcn/relnotes (update with its `sync.sh`, never by hand) |
| `templates/` | `base.html` (head/foot, the item and legend blocks), one file per page, `error.html` |
| `assets/` | `style.css` and `fonts/` (copies from open/base/ui, never edited here); `registra.css` for the app's rules; `draft.js` for the draft editor (optional: the form works without it; its `toot`/`levelOf` mirror `toot.go`/`model.go`, change both together); nothing inline |
| `VISUAL.md` | the visual standard (copy from open/base/ui) |
| `*_test.go`, `testdata/` | tests; the 35 real posts and the three published on 2026-11-22 (golden) |
| `.gitlab-ci.yml` | shared security stage + tests on both databases + image build on `main` |
| `Dockerfile`, `.dockerignore` | the image (distroless nonroot, static binary) |
| `docker-compose.yml`, `.env.example`, `panel.env.example`, `config.example.yaml`, `auth.example.yaml`, `contrib/initdb/` | the install in the README, named as go-app-template's 0004 says: registra + PostgreSQL (database and role made on first boot); `.env` is compose's (passwords, image, port), `panel.env` the app's secrets, `config.example.yaml` the settings file and `auth.example.yaml` the providers file, both in `./config` mounted read-only at `/config` (`TestConfigFile`, `TestAuthExample`) |
| `deploy/k8s.yaml` | the example for Kubernetes, to copy into the repository that deploys; change it with the README |
| `identity_test.go` | `TestProductionIdentity`: what production's sessions, tokens and data depend on, as literals (decision 0011); never edit it for a rename |
| `docs/decisions/` | one short file per decision that is expensive to change (data model, sign-in, grants, storage; 0009: no worker); see its README |

## Rules a change must keep

Rules 1–19 are the template's, in its order: what each means here, and where registra differs,
the decision that says why. Rules 20–22 are registra's own.

1. **Shared code comes from goweb, never copied** (goweb 0002, 0006). Sign-in, API shape, tokens,
   the API page, database helpers, config reload, the report queue: `go get
   gitlab.gutocarvalho.net/open/base/goweb@vX`. A fix goes to goweb first, then `go get` here.
   The look is the exception: copied from open/base/ui (rule 17).
2. **Config — settings only in `registra.yaml`, the env holds secrets** (decisions 0007 and
   0010, `config_file.go`; the template's YAML first, goweb 0011). Each file key stands for one
   internal `REGISTRA_*` name and goes through the same checks in `loadConfigFrom`; `fileSettings.over`
   gives a setting only from the file (its default when left out), never from the env. The env
   holds only `REGISTRA_LISTEN`, `REGISTRA_DATA_DIR`, `REGISTRA_DB`, `REGISTRA_AUTH_DB`, `REGISTRA_CONFIG`, the secrets
   (`REGISTRA_SECRET`, `REGISTRA_CLIENT_SECRET`, `REGISTRA_MASTODON_TOKEN`) and the names a `*_env`
   key chooses; a former setting variable there refuses the start (`checkEnv`, server and
   commands), naming the variable and its key, never the value (`TestEnvRefusesFormerSettings`,
   `TestProductionSettings`). Every `UPDATES_*` name (the prefix up to 0.12) refuses the start too,
   with its `REGISTRA_*` name or its key (`checkOldNames`, before the database opens), and so does
   a `*_env` key that names one (`TestOldNamesRefused`; decision 0011). The server needs
   `REGISTRA_CONFIG`. A new setting gets a key in
   `fileKeys` and `fileConfig` (no variable of its own), a line in `config.example.yaml`
   (`TestConfigFile`) and a test. An unknown key is refused; errors never echo a value. Only
   `liveKeys` (the posting settings) change while running (through `s.posting()`), the rest at start; a file that does not load is refused and
   the last good one stays, across restarts (`TestConfigFileReload`). Secrets never in the
   repository, the image or the logs. There is no settings page.
3. **Both databases** (goweb 0010; decision 0006). `REGISTRA_DB` is a postgres:// DSN or a SQLite
   path. SQL is written once: `?` placeholders through the store's `rdb`/`rtx`, nothing
   SQLite-only, times through `s.at` and `dbTime`. A new PostgreSQL table or column is a new
   migration in `pgSchema`; migrations only append, a released one is never edited or
   reordered; goweb's (`confkit`, `report`) come after the app's. Store tests use `testDB` and
   run on both (`GOWEB_TEST_BACKEND=postgres GOWEB_TEST_POSTGRES=postgres://...`); CI runs both.
4. **Sign-in is goweb's — differs: no local accounts** (goweb 0003, 0004, 0007; decision 0003).
   Mastodon roles (bolha.us: Fundador admin, Magos editor, others viewer) or OIDC; goweb's local
   accounts are refused at start (`noLocalAccounts`, `TestNoLocalAccounts`; CHANGELOG 0.11.2, no
   decision): registra has no command to create them nor a way to end their tokens. The public
   pages need no sign-in; the draft pages need it, and a form that changes something goes
   through `CSRF` (`TestViewerCannotPublishOrEdit`). Never write sign-in code here.
   **Identities never follow a rename** (decision 0011): goweb's App stays `updates` (`authApp`,
   set after `auth.FromEnv`: the cookies `__Host-updates*` and their signature), and so do the
   draft tokens' `updates_` prefix and `draft-tokens.json`, `sessions.json`, the provider ids,
   `updates-lang`, `updates.db`, the tables and `registra-1` (`TestProductionIdentity`, keep the
   file as it is; `TestReportIdentity`).
5. **Accounts end with their tokens — differs: there are no accounts here to end** (rule 4), so
   no `user` command and no `TestUserCLI`. Revoked sessions persist in `sessions.json`,
   by default in the data directory, `sign_in.sessions_file` to move it (`TestLogoutEndsTheSession`, `TestSessionsFileInDataDir`).
6. **The API follows goweb's standard** (goweb 0008, 0009,
   [api-standard.md](https://gitlab.gutocarvalho.net/open/base/goweb/-/blob/main/docs/api-standard.md);
   decision 0005). `/api/v1` on `api.Router`. **Differs: reads are public** (decision 0005: they
   return only what the site and the feeds publish, never drafts, never who published); writes
   only with `RequireScope` and `drafts:write` (Bearer only, never a session;
   `TestAPIDraftScopes`). Lists with `total/limit/offset`, errors from goweb's `api`, the common
   health answer. `openapi.yaml` and the routes change together (`TestAPIContract`).
7. **`/api-docs` — differs: documentation only.** goweb's `apidocs` page (`handleAPIDocs`,
   `TestAPIDocsPage`) with no web tokens: reads need none (decision 0005), and draft tokens come
   only from `registra token add` (their own file, `draft-tokens.json`; decision 0003).
8. **Background work — differs: no worker** (decision 0009; the template's is goweb 0006). The
   reporter (`rep.Run`) and the config reloader (`cf.rl.Run`) are goroutines of the server,
   started in `main.go` and stopped with it. With several replicas the reporter runs in one of
   them (goweb `lease`, decision 0012). Posting to Mastodon happens inside a person's request. A
   periodic job of its own or a report-only install brings the template's worker with goweb `jobs`, and the reporter moves
   into it. Nothing in cron.
9. **Notifications are not here.** Posting to @atualizacoes is the app's job (rules 20–22), not a
   notification. When registra needs notifications, use goweb's `notify` the way rastreia does.
10. **Security headers on every response**, errors and assets included: strict CSP with no
    `unsafe-inline`, `nosniff`, `Referrer-Policy`, frame denial (`TestSecurityHeadersEverywhere`).
    Pages have no inline script, style or event handler (`TestPagesHaveNothingInline`). If a page
    needs more, loosen one directive and write why next to it.
11. **No internal detail on a page or in an API answer.** Database, upstream or file errors are
    logged; the visitor gets the translated error page with the status (`renderError`), the API
    `internal` (`apiFail`). Panics cost one request a 500 (`TestPanicIsContained`).
12. **Reporting to vigia stays in `report.go`** (goweb 0013; registra is the template's example).
    Off without `vigia_central` (`TestReportOffQueuesNothing`); the token comes from the
    variable `vigia_central.token_env` names. Each public change is
    queued in the same transaction (`reportRound`), only public state (`TestReportPublicStateOnly`);
    `registra report-all` resends everything. It plugs in from its `init` (the hooks in main.go,
    config_file.go and store.go); nothing else calls it. **To remove it**: delete `report.go` and
    `report_test.go`, the lines marked `remove this line with report.go` and the commented
    reporting keys in `config.example.yaml` and `panel.env.example`
    (`TestBuildsWithoutReport` does exactly that, then vets, builds and runs the app without
    goweb/report). **Differs: no headless mode** (decision 0009).
13. **The healthcheck follows REGISTRA_LISTEN** in every form (`:8080`, `0.0.0.0:9000`, `[::1]:7000`)
    (`TestHealthURL`). Never hardcode the port anywhere else.
14. **Timeouts and limits.** The server has read/write/idle timeouts and a header limit. Every
    handler's own work (outbound calls included) must finish well inside `WriteTimeout` (the
    Mastodon post has 20 s of it). Every read from the network or a client has a size limit
    (`http.MaxBytesReader`, `io.LimitReader`), every draft form capped before the sign-in's form
    check reads it (`TestFormBodyLimit`). Outbound HTTP clients have a timeout; the reporter's
    calls run outside any request, each with its client timeout.
15. **Both languages.** Every text exists in pt and en (`TestTextsInBothLanguages`,
    `TestLanguage`); e-mails and messages the app sends too.
16. **Container**: static binary, distroless nonroot (65532), read-only root, no capabilities,
    `no-new-privileges`, a memory limit (docker-compose.yml).
17. **The look is [VISUAL.md](VISUAL.md)**, from `open/base/ui`: `assets/style.css`,
    `assets/fonts/` and `VISUAL.md` are copies made by its `sync.sh` (never edit them here; app
    rules go in `assets/registra.css`) and its `check.sh` must pass. Light and dark, Ubuntu (CSP
    `font-src 'self'`, `TestFontsServed`), header with the bubble, hero, cards, pills, the fixed
    footer, badges explained on the page. `family` (`bolha` yellow, `gcn` red)
    sets the accent (`TestFamily`); the vigia product uses `gcn`, as `config.example.yaml` and
    production do (the code's default stays `bolha`).
18. **Tests run in CI for real**, offline (fake Mastodon and central with httptest), on both
    databases. If a test needs PostgreSQL or Redis, add the service to the CI test job and make
    the test refuse a database whose name does not end in `_test`. A test skipped in CI is a gap.
    A behaviour change comes with its test.
19. **Expensive decisions are written down** in `docs/decisions/` (see its README), in the same
    commit as the change. Read them before undoing something that looks odd.
20. **Nothing unpublished is public.** Every public query filters on `published`
    (`TestOnlyPublishedRoundsArePublic`, `TestSearch`). A token creates drafts (at most 20
    waiting, `TestDraftCapPerToken`) and sees, changes and discards its own while they are drafts
    (`api_drafts.go`, decision 0008, `TestAPIOwnDrafts`); publishing is a person, behind sign-in
    and CSRF, posting exactly the previewed text once
    ([0003](docs/decisions/0003-draft-tokens-and-publishing.md), `TestPublishToMastodon`,
    `TestConcurrentPublishPostsOnce`, `TestLostAnswerNeverPostsTwice`).
21. **A published round leaves only by retraction** (decision 0004): an editor, behind sign-in and
    CSRF, with a reason; the post is deleted first and the round changes only on 200 or 404
    (`TestRetractDeletesPostAndHidesRound`, `TestRetractKeepsRoundWhenDeleteFails`). No token or
    API route can retract.
    **Several replicas** (decision 0012): a change to a round starts with `lockDraft` or `apiLock`
    and uses the request they return; never a mutex. Tokens and ended sessions go through
    `signInDB`, in the server and in the `token` command (`TestReplicas`,
    `TestReplicasPublishOnce`, `TestReplicasDraftCap`, `TestRoundBusy`).
22. **The post's format is the house format** (`TestTootMatchesPublishedPosts`). Change it only
    with the people who publish, and update the golden files in the same commit.

## Releasing

- `VERSION` holds `X.Y.Z`; CI adds the build number (`X.Y.Z-BUILD`, shown in the footer and in
  `/release-notes.json`). A fix is a patch, a new feature or option a minor, a breaking change a
  major; docs, tests or CI alone need no bump.
- Every version needs its `CHANGELOG.md` entry (`TestChangelogHasVersion`). It is also the public
  `/release-notes` page, so write it for the people who use the app. Unreleased work can sit
  under `## Unreleased`.
- Images go to `registry.gutocarvalho.net/images/registra` (never the project's own registry).
  Pin the immutable `X.Y.Z-BUILD` tag in deployments.
- Upgrading goweb: read its CHANGELOG, `go get ...@vX.Y.Z`, run both test rounds (SQLite and
  `GOWEB_TEST_BACKEND=postgres`).
- Code, comments, commits and the README in English; the app's pages in pt and en. Keep commits
  small with a message that says why.

## Security checks

CI runs `go vet`, the `gofmt` check, the tests on both databases and govulncheck in the test
job, and the shared security stage from open/base/ci-templates: betterleaks 2 (with
`.betterleaks.toml`), govulncheck and trivy block; gosec, semgrep, hadolint, yamllint, shellcheck
and poutine inform. `scripts/pre-pr.sh` runs the same gates locally. Fix findings at the root;
for a false positive use a narrow `#nosec G### -- reason`, never a broader exception. Before a
release that touches sign-in, permissions, outbound requests or user content, also review it by
hand (`bolha-sec` modes 1+2): scanners don't see authorization.
