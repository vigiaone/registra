# 0005. API under /api/v1, public reads, OpenAPI contract

- Status: Accepted
- Date: 2026-12-16

## Context

updates had one API route, `POST /api/drafts`, for agents. The other apps of the family
(cve-watch, atualiza) need to read what was updated (to link a CVE to the round that fixed it,
for instance), and outside people asked for the history without scraping the feeds. Each app
had its own JSON helpers and error shapes.

## Decision

- The API follows open/base/goweb's `api` package (its decision 0009): routes under `/api/v1`,
  one error body, `total/limit/offset` lists, RFC 3339 UTC times, the common health answer.
- `openapi.yaml` is the contract, embedded and served at `/api/v1/openapi.json`;
  `TestAPIContract` fails when a route and the document differ.
- Reads are public, because they return only what the site and the feeds already publish:
  published rounds, never drafts, never who published.
- Drafts need a token with the `drafts:write` scope (`RequireScope`: Bearer only, so no browser
  session and no CSRF). The draft tokens file sets `DefaultScopes: [drafts:write]`, so tokens
  made before keep working; it holds nothing else. `POST /api/drafts` stays until 0.5.0.

## Consequences

Other apps and people can integrate from the document alone. A new route needs the document
changed in the same commit. If a read ever needs data the site does not show, it needs a token
and its own scope.
