# 0012. The app can run several replicas

- Status: Accepted
- Date: 2026-12-23

## Context

Three things tied registra to one process: the draft tokens and ended sessions in files, the lock
that keeps two clicks from posting a round twice (0003), and the cap on a token's drafts, counted
under a mutex. The reporter (0009) also expected to be alone. The sign-in itself is in signed
cookies, so it already works across replicas.

## Decision

- `REGISTRA_AUTH_DB` puts tokens and ended sessions in a database, with a PostgreSQL role of their
  own:
  [decision 0005 of go-app-template](https://gitlab.gutocarvalho.net/open/base/go-app-template/-/blob/main/docs/decisions/0005-panel-state-in-a-database.md),
  as it is. Without it nothing changes.
- The lock on a round is a goweb `lease`: a row with a term, so it works behind a pooler and ends
  by itself if the process dies. Its 90 s are longer than the request may last (45 s of its own
  work, 20 s for Mastodon). The next request waits 5 s, then answers 409 `busy`. Mastodon's
  idempotency key and the search for an earlier post stay as the second defence.
- The cap is counted in the transaction that creates the draft, behind the lock that gives the id.
- The reporter runs under a lease too. A change made at another replica goes out within its
  interval, 30 s.

## Consequences

- The app can be replaced without a gap. If a process dies while posting, its round answers `busy`
  for up to 90 s, then can be retried as before.
- Several replicas need PostgreSQL. After going back to the files, a token revoked meanwhile works
  again.
