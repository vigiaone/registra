# 0010. Settings only in registra.yaml; the environment holds secrets

- Status: Accepted
- Date: 2026-12-21
- Supersedes: the fallback part of [0007](0007-yaml-settings.md)

## Context

0007 put the global settings in `registra.yaml`, each key winning over its `UPDATES_*`
variable, and kept the variables as a fallback: without the file, or for a key the file left
out, the environment still set things. So a setting could live in two places, and production's
env file still carried two of them (`UPDATES_TRUSTED_PROXIES`, `UPDATES_AUTH_CONFIG`) that the
file had no key for. The owner decided the environment is for secrets only. registra is 0.x, so
this goes in a minor, marked Breaking.

## Decision

- **Every setting that is not a secret comes only from `registra.yaml`** (`UPDATES_CONFIG`).
  Inside, the keys still stand for the old variable names (`fileKeys`) and go through the same
  checks, but `fileSettings.over` gives a setting only from the file; a key the file leaves out
  takes its default, never the variable. The server refuses to start without `UPDATES_CONFIG`;
  the one-off commands run on the defaults without it.
- **The environment keeps only**: `UPDATES_LISTEN` (the healthcheck reads it),
  `UPDATES_DATA_DIR`, `UPDATES_DB` (the file's last good copy lives there), `UPDATES_CONFIG`, the
  secrets (`UPDATES_SECRET`, `UPDATES_CLIENT_SECRET`, `UPDATES_MASTODON_TOKEN`) and the
  variables a `*_env` key names (`vigia_central.token_env`; `client_id_env` and
  `client_secret_env` in the providers file).
- **A former setting variable set in the environment refuses the start** (server and commands),
  naming each variable and the key that replaces it, never the value. Empty counts as unset.
  goweb's sign-in variables with no key here (`UPDATES_AUTH`, `UPDATES_SESSION_TTL`,
  `UPDATES_GLOBAL_ADMINS`, `UPDATES_OIDC_*`, `UPDATES_USERS_FILE`, `UPDATES_TOTP_LEVEL`) are
  refused the same way, pointing at the providers file.
- **New keys** for what was only a variable: `trusted_proxies`, `sign_in.client_id` (the sign-in
  app's id, as centraliza's `sign_in.client_id`; its secret stays `UPDATES_CLIENT_SECRET`),
  `sign_in.providers_file` (goweb's providers file, `UPDATES_AUTH_CONFIG`; its provider ids are
  the owners of sessions and tokens and are never renamed), `sign_in.sessions_file` and
  `instance_name`.
- A `*_env` key can't move a setting back to the environment: a name it gives that is a setting
  is still read from the file. The one exception is `UPDATES_CLIENT_ID`, which providers files
  name as `client_id_env` (production's does): then it is a name the file chose, and allowed.

## Consequences

One place per setting; changing one is a commit to the file. An install upgrading from 0.11
moves its setting variables into the file before starting 0.12.0, and the refusal message
lists exactly what to move. A new setting is a key in `fileKeys` and `fileConfig`, checked in
`loadConfigFrom`, a line in `config.example.yaml` (`TestConfigFile`) and a test; it never gets a
variable of its own.
