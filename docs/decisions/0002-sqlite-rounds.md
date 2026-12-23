# 0002. Rounds in one SQLite file, drafts never public

- Status: Accepted (one replica: superseded by 0012) (storage amended by 0006)
- Date: 2026-11-22

## Context

The log needs structured data (app, versions, family, security) that a Mastodon post cannot
carry, a place for drafts waiting for a person, and the history of each app. It is small: a
few rounds a day, a few hundred items a year.

## Decision

- One SQLite file (`goweb/sqlitekit`, WAL) in `UPDATES_DATA_DIR`: tables `rounds` and `items`.
  The app runs as one replica (Recreate) with the file on a volume.
- A round's status is `draft`, `publishing`, `published` or `discarded`. Every public query
  (pages, feeds) filters on `published`; a test checks that drafts, interrupted posts and
  discarded rounds appear nowhere public.
- Ids are `YYYY-MM-DD-NN` in America/Sao_Paulo, readable in links and posts.
- Imported posts are rounds like the others, with the post's id in a unique column, so the
  import can run again.

## Consequences

Backups are one file. Two replicas would need another store. Published rounds are not edited
in the app (the post already went out); a correction is a new round.
