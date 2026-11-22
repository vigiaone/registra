# updates


One-line description of what updates does and for whom.

## Contents

- [Using it](#using-it)
- [Testing and security](#testing-and-security)
- [Architecture](#architecture)
- [Install](#install)
- [Development](#development)
- [License](#license)

## Using it

Open the site. Pages are in Portuguese and English: the browser's language is used, and the
PT/EN links switch it (remembered in a cookie). Release notes are at `/release-notes`, and
the same data as JSON at `/release-notes.json`.

## Testing and security

**Every pipeline.** GitLab CI ([`.gitlab-ci.yml`](.gitlab-ci.yml), plus the shared security
stage from `open/gcn/ci-templates`, file `security.yml`) runs on every push to `main` and on
merge requests. The image is built and published only from `main`.

- Blocking (the pipeline fails and no image is published):
  - `go vet`, a `gofmt` check and the test suite;
  - `govulncheck`: known vulnerabilities in Go code paths this app actually reaches;
  - `betterleaks`: secrets committed to the repository (maintained Gitleaks successor, v1);
  - `trivy`: critical vulnerabilities that have a fix, secrets and misconfigurations.
- Informative (reported, not blocking): `gosec`, `semgrep`, `hadolint` (Dockerfile), `yamllint`,
  and `poutine` (security of the CI pipeline itself).

**The test suite** runs the real routes and templates:

- security headers on every response (CSP without inline code, `nosniff`, referrer and frame
  policies), and no inline script or style in any page, so the CSP really holds;
- pages, 404, health check, robots.txt, release notes page and JSON, and that every `VERSION`
  has its changelog entry;
- language choice (query, cookie, browser, default) and every text present in both languages;
- a panic costs one request a 500 without showing its text;
- the container healthcheck finds the server whatever form `UPDATES_LISTEN` takes; bad settings
  are refused at start.

**Reviews.** None yet beyond the automated checks above. List here what is actually done
(manual review, Strix runs) with dates; don't claim more.

**Reporting a vulnerability.** Write to contato@gutocarvalho.net. Please don't open a public
issue for it.

## Architecture

**Why it exists.** Say what problem the app solves and why it is its own app.

**How it works.**

1. The browser asks for a page; the server picks the language and renders the page from the
   embedded templates.
2. Static files (CSS) come from the binary itself under `/assets/`.
3. The release notes are parsed from the embedded `CHANGELOG.md` at start.

**Components.**

```
browser ──HTTPS──▶ reverse proxy ──HTTP──▶ updates (one static binary)
                                            ├─ templates/ and assets/ (embedded)
                                            └─ CHANGELOG.md, VERSION (embedded)
```

**Where data lives.** Nowhere: the app keeps no state. The only thing it sets is the language
cookie in the browser. (Update this when the app gets a database or a cache: say which data goes
where and for how long.)

## Install

```sh
cp .env.example .env     # adjust if needed
docker compose up -d --build
```

It listens on 127.0.0.1:8080; put it behind your reverse proxy with HTTPS. Settings:

| Variable | Default | Meaning |
|---|---|---|
| `UPDATES_LISTEN` | `:8080` | address to listen on (`host:port` or `:port`); the healthcheck follows it |
| `UPDATES_LANG` | `en` | language when the browser asks for neither pt nor en |

The published image is `registry.gutocarvalho.net/images/updates:<X.Y.Z-BUILD>`.

## Development

See [AGENTS.md](AGENTS.md) for the commands, the map of the code and the rules a change must keep,
and [docs/decisions/](docs/decisions/) for why the expensive choices were made.

## License

AGPL-3.0-or-later. See [LICENSE](LICENSE).
