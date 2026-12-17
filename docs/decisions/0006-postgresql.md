# 0006. PostgreSQL beside SQLite, then PostgreSQL only

- Status: Accepted
- Date: 2026-12-17

## Context

The four apps of the family (vigia, rastreia, atualiza, registra) move to one standard: a
PostgreSQL database each, on the same host, backed up together. registra kept its rounds in a
SQLite file on a volume (0002), which also tied it to one replica and one machine. goweb 0.11
reads and writes both databases (`pgkit`, `dbkit`).

## Decision

- `UPDATES_DB` is a `postgres://` DSN or a SQLite path (default `<UPDATES_DATA_DIR>/updates.db`,
  so an install without it works as before). The draft tokens stay in `UPDATES_DATA_DIR`.
- The SQL is written once: `?` placeholders, rebound on PostgreSQL. Nothing SQLite-only (no
  two-argument `MAX`, no bare columns in `GROUP BY`); flags are tested as booleans.
- On PostgreSQL times are `TIMESTAMPTZ`, NULL for "never" (SQLite keeps Unix seconds, 0); flags
  are `BOOLEAN`. Both read back in America/Sao_Paulo, so a round's day does not move.
- Ids stay `YYYY-MM-DD-NN`; on PostgreSQL creating a round takes a transaction lock, so two
  drafts at once never pick the same number.
- `registra import-sqlite <file>` copies a SQLite file into an empty PostgreSQL database in one
  transaction and compares the counts. It refuses a database that already has rounds.
- Every store test runs on both databases (CI runs the suite twice).

## Consequences

The SQLite path stays until every install has moved; then a later version drops it and 0002's
"one file" no longer applies. Backups are the PostgreSQL dumps of the host. More than one
replica is possible on PostgreSQL, but sign-in state and draft tokens are still files.
