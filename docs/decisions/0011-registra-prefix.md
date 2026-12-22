# 0011. The variables are REGISTRA_*; the identities stay updates

- Status: Accepted
- Date: 2026-12-22

## Context

registra was called updates until 0.5.0, and its variables kept the old name: `UPDATES_SECRET`,
`UPDATES_DB`, `UPDATES_CONFIG`... go-app-template's
[decision 0004](https://gitlab.gutocarvalho.net/open/base/go-app-template/-/blob/main/docs/decisions/0004-names-and-files.md)
derives every name from the repository's: prefix `REGISTRA_`, `config/registra.yaml` and
`config/auth.yaml` mounted at `/config`, `panel.env` for the secrets, `db.env` for the DSN.

Several things that production depends on were also derived from the old name, and moving them
would end every session, every draft token or the database:
- goweb's `auth.FromEnv` turns the prefix into `Config.App`, which names the cookies
  (`__Host-updates`, `-state`, `-csrf`) and is mixed into the session cookie's signature;
- the draft tokens start with `updates_` and live in `draft-tokens.json`;
- `sessions.json`, the provider ids `mastodon` and `vigia`, the language cookie `updates-lang`,
  the SQLite default `updates.db`, the tables and the migration `registra-1`.

## Decision

- **Every variable registra reads starts with `REGISTRA_`** (`envPrefix`). `VIGIA_CENTRAL_TOKEN`
  is the family's shared name and keeps it.
- **The identities do not move.** goweb's App is set back to `updates` after `auth.FromEnv`
  (`authApp`); the token prefix, the file names, the provider ids, the cookies and the database
  names are unchanged. `TestProductionIdentity` pins them as literals; it was committed before
  the rename and passes on it byte for byte (it names variables only through `envPrefix`).
  `TestReportIdentity` pins what the central knows registra by.
- **An old name refuses start** (`checkOldNames`, server and commands): every `UPDATES_*`
  variable set and not empty stops the process with `UPDATES_X is no longer read: rename it to
  REGISTRA_X`, or, for a former setting, the `registra.yaml` key that holds it now; never its
  value. It runs before the database opens, so a forgotten `UPDATES_DB` can't fall back to a
  SQLite file.
- **A `*_env` key naming an `UPDATES_*` variable is refused** (`checkOldEnvKeys`): the providers
  file's `client_id_env`/`client_secret_env` (and `vigia_central.token_env`, which goweb already
  limits to `VIGIA_CENTRAL_*`). The variable it names would be refused, so the key must move too.
- The repository follows 0004: `config.example.yaml`, `auth.example.yaml`, `panel.env.example`
  (was `registra.env.example`); compose mounts `./config:/config:ro` and sets
  `REGISTRA_CONFIG=/config/registra.yaml`.

## Consequences

- One breaking release, 1.0.0: the env file and the providers file are renamed together with the
  image, in one restart. Sessions, draft tokens and data survive it.
- `UPDATES_` stays in the code as `oldPrefix` and `authApp`, and in the identity literals. Moving
  an identity is its own decision, with a way for the old sessions and tokens to keep working.
