# 0009. No worker: the server runs the little background work there is

- Status: Accepted (one instance per database: superseded by 0012)
- Date: 2026-12-21

## Context

The go-app-template (rule 8) puts background work in a `worker` command, its own container,
with jobs scheduled in the database (goweb `jobs`); rule 12 lets an installation run headless
(only the worker, no panel). registra's background work is two loops: the reporter that sends
queued public changes to a central platform (goweb `report`, off without `vigia_central`), and
the reloader that rereads `registra.yaml` every 30 s (decision 0007). Everything else, posting
to Mastodon included, happens inside a request a person makes.

## Decision

- No `worker` command and no headless mode. The reporter (`rep.Run`) and the config reloader
  (`cf.rl.Run`) are goroutines of the server, started in `main.go` and stopped with it.
- The reporter's queue is in the database, written in the same transaction as the change
  (`reportRound`), so a restart loses nothing; `registra report-all` resends everything.
- One instance per database: nothing here coordinates two servers' loops.

## Consequences

One container to run and nothing to schedule. The server's process carries the outbound calls
to the central platform, each with its client timeout, outside any request. Revisit when
registra needs a periodic job of its own (a scheduled import, a digest, notifications), more
than one replica, or an installation that only reports without the site:
then add the template's worker with goweb `jobs` and move the reporter into it.
