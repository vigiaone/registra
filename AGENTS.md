# AGENTS.md — registra


Before a merge request, run `scripts/pre-pr.sh` (the pipeline's gates, locally, in Docker) and follow
[CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

```sh
gofmt -l .                  # must print nothing
go vet ./...
go test -p 1 ./...          # what CI runs (no -race: CI builds with CGO_ENABLED=0)
go install golang.org/x/vuln/cmd/govulncheck@v1.9.0 && "$(go env GOPATH)/bin/govulncheck" ./...
scripts/pre-pr.sh           # every CI gate, locally (Docker only); --quick while iterating
docker build --build-arg BUILD=local -t registra:local .
```

Run it: `go run .` and open http://127.0.0.1:8080. Settings are UPDATES_* variables
(`registra.env.example`).

## Map

| File | What it holds |
|---|---|
| `main.go` | config from env (UPDATES_*), commands (`token`, `import-mastodon`, `security`, `import-sqlite`), `-healthcheck`, the HTTP server with its timeouts |
| `model.go` | `Round` and `Item`, `validate` (everything a post carries), `levelOf` |
| `toot.go` | the post's text (`toot`) and the preview hash |
| `store.go` | PostgreSQL or SQLite (goweb pgkit/sqlitekit, decision 0006): rounds, items, the status transitions, public queries |
| `config_file.go` | `registra.yaml` (decision 0007): keys → `UPDATES_*`, reload, `GET /api/v1/config` |
| `search.go` | `/search` and `GET /api/v1/search`: the query, the SQL (both databases), the page |
| `api_drafts.go` | a draft token's own drafts: `GET`/`PUT`/`DELETE /api/v1/drafts[/{id}]` (decision 0008) |
| `report.go` | reporting to a central platform (goweb `report`): `newReporter`; the store queues each public change in its transaction (`reportRound`, `reportAll`) |
| `importdb.go` | `import-sqlite`: a SQLite file into an empty PostgreSQL database |
| `testdb_test.go` | `testDB`: each test's database, SQLite or (with `GOWEB_TEST_BACKEND=postgres`) a throwaway PostgreSQL one |
| `server.go` | routes, security headers, cache rules, panic recovery, rendering |
| `pages.go` | public pages and the draft pages (edit, publish, discard, retract) |
| `api.go` | the API on goweb's `api.Router`: public reads (rounds, apps, search, config, health) and the draft routes (`RequireScope` drafts:write; `POST /api/drafts` alias kept) |
| `apidocs_test.go`, `templates/apidocs.html` | `/api-docs`, the menu's API page: goweb `apidocs`, documentation only (`handleAPIDocs` in `server.go`) |
| `openapi.yaml` | the API's contract (OpenAPI 3.1), embedded and served at `/api/v1/openapi.json`; `TestAPIContract` holds it against the routes: change both together |
| `feeds.go` | Atom and JSON Feed |
| `mastodon.go` | posting to the official account and reading timelines |
| `importer.go` | the "Updates" posts already on Mastodon → rounds |
| `i18n.go` | every text in pt and en; language choice; template helpers |
| `version.go` | version `X.Y.Z-BUILD` from `VERSION` + CI build number; releases from `CHANGELOG.md` |
| `internal/relnotes/` | copy of open/gcn/relnotes (update with its `sync.sh`, never by hand) |
| `templates/` | `base.html` (head/foot, the item and legend blocks), one file per page, `error.html` |
| `assets/` | `style.css` (copy from open/base/ui, never edited here); `registra.css` for the app's rules; `draft.js` for the draft editor (optional: the form works without it; its `toot`/`levelOf` mirror `toot.go`/`model.go`, change both together); nothing inline |
| `VISUAL.md` | the visual standard (copy from open/base/ui) |
| `*_test.go`, `testdata/` | tests; the 35 real posts and the three published on 2026-11-22 (golden) |
| `.gitlab-ci.yml` | shared security stage + test job + image build on `main` |
| `Dockerfile`, `.dockerignore` | the image (distroless nonroot, static binary) |
| `docker-compose.yml`, `.env.example`, `registra.env.example`, `config.example.yaml`, `contrib/initdb/` | the install in the README: registra + PostgreSQL (database and role made on first boot); `.env` is compose's (passwords, image, port), `registra.env` the app's |
| `docs/decisions/` | one short file per decision that is expensive to change (data model, sign-in, grants, storage; 0009: no worker) |

## Rules a change must keep

1. **Security headers on every response**, errors and assets included: strict CSP with no
   `unsafe-inline`, `nosniff`, `Referrer-Policy`, frame denial (`TestSecurityHeadersEverywhere`).
   Pages have no inline script, style or event handler (`TestPagesHaveNothingInline`). If a page
   needs more, loosen one directive and write why next to it.
2. **No internal detail on a page.** Database, upstream or file errors are logged; the visitor
   gets the translated error page with the status (`renderError`). Panics cost one request a 500
   (`TestPanicIsContained`).
3. **The healthcheck follows UPDATES_LISTEN** in every form (`:8080`, `0.0.0.0:9000`, `[::1]:7000`)
   (`TestHealthURL`). Never hardcode the port anywhere else.
4. **Timeouts and limits.** The server has read/write/idle timeouts and a header limit. Every
   handler's own work (outbound calls included) must finish well inside `WriteTimeout`. Every
   read from the network or a client has a size limit (`http.MaxBytesReader`, `io.LimitReader`).
   Outbound HTTP clients have a timeout.
5. **Both languages.** Every text exists in pt and en (`TestTextsInBothLanguages`); e-mails and
   messages the app sends too.
6. **Tests run in CI for real.** If a test needs PostgreSQL or Redis, add the service to the CI
   test job (template in `.gitlab-ci.yml`) and make the test refuse a database whose name does
   not end in `_test`. A test skipped in CI is a gap.
7. **Config from `registra.yaml` over the env** (decision 0007, `config_file.go`): each file key
   stands for one `UPDATES_*` variable and goes through the same checks in `loadConfigFrom`; a new
   setting gets its variable, its key in `fileKeys` and `fileConfig`, and a test. Secrets and
   listen/data/db only from env; an unknown key is refused; errors never echo a value. Only
   `liveKeys` change while running (through `s.posting()`), the rest at start. Secrets never in
   the repository, the image or the logs.
8. **Container**: static binary, distroless nonroot (65532), read-only root, no capabilities.
9. **The look is [VISUAL.md](VISUAL.md)**, from `open/base/ui`: `assets/style.css` and
   `VISUAL.md` are copies made by its `sync.sh` (never edit them here; app rules go in a second
   stylesheet) and its `check.sh` must pass. Light and dark, Ubuntu (from `assets/fonts/`, CSP `font-src 'self'`), header with the
   bubble, hero, cards, pills, the fixed footer, badges explained on the page. `UPDATES_FAMILY` (`bolha` yellow, `gcn` red) sets the accent;
   `new.sh` picked it from the path.
10. **Nothing unpublished is public.** Every public query filters on `published`
    (`TestOnlyPublishedRoundsArePublic`, `TestSearch`). A token creates drafts and sees, changes
    and discards its own while they are drafts (`api_drafts.go`, decision 0008,
    `TestAPIOwnDrafts`); publishing is a person,
    behind sign-in and CSRF, posting exactly the previewed text once
    ([0003](docs/decisions/0003-draft-tokens-and-publishing.md), `TestPublishToMastodon`).
11. **The post's format is the house format** (`TestTootMatchesPublishedPosts`). Change it only
    with the people who publish, and update the golden files in the same commit.
12. **SQL is written once for both databases** (decision 0006): `?` placeholders through the
    store's `rdb`/`rtx`, nothing SQLite-only, times through `s.at` and `dbTime`, a new
    PostgreSQL table or column is a new migration in `pgSchema` (never edit a released one).
    Run the tests on both: `GOWEB_TEST_BACKEND=postgres GOWEB_TEST_POSTGRES=postgres://...`.
13. **Expensive decisions are written down** in `docs/decisions/` (see its README), in the same
    commit as the change. Read them before undoing something that looks odd.

## Releasing

- `VERSION` holds `X.Y.Z`; CI adds the build number (`X.Y.Z-BUILD`, shown in the footer and in
  `/release-notes.json`). A fix is a patch, a new feature or option a minor, a breaking change a
  major; docs, tests or CI alone need no bump.
- Every version needs its `CHANGELOG.md` entry (`TestChangelogHasVersion`). It is also the public
  `/release-notes` page, so write it for the people who use the app. Unreleased work can sit
  under `## Unreleased`.
- Images go to `registry.gutocarvalho.net/images/<app>` (never the project's own registry). Pin
  the immutable `X.Y.Z-BUILD` tag in deployments.
- Upgrading goweb: read its CHANGELOG, `go get ...@vX.Y.Z`, run both test rounds (SQLite and
  `GOWEB_TEST_BACKEND=postgres`).
- Code, comments, commits and the README in English; the app's pages in pt and en. Keep commits
  small with a message that says why.

## Security checks

CI runs `go vet`, the `gofmt` check, the tests and govulncheck in the test job, and the shared
security stage from open/base/ci-templates: betterleaks, govulncheck and trivy block; gosec,
semgrep, hadolint, yamllint, shellcheck and poutine inform. Fix findings at the root; for a
false positive use a narrow `#nosec G### -- reason`, never a broader exception. Before a
release that touches sign-in, permissions, outbound requests or user content, also review it
by hand (`bolha-sec` modes 1+2): scanners don't see authorization.
