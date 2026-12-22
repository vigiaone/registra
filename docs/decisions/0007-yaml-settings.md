# 0007. Global settings in registra.yaml; the screen is for publishing and finding

- Status: Accepted; its fallback to the variables superseded by [0010](0010-settings-only-in-the-file.md)
- Date: 2026-12-17

## Context

The four apps of the family move to one standard: one YAML file per app, written by the
pipeline, secrets out of it, the file winning over the database. In atualiza and rastreia the
file holds lists (monitors, products) that the screen and the API complete. registra has no
such list: its settings are global (language, look, who signs in, how posts go out) and change
rarely. Its screen is for publishing drafts and finding past versions.

## Decision

- `UPDATES_CONFIG` points at `registra.yaml`. Each key stands for one `UPDATES_*` variable and
  goes through the same checks; a key the file sets wins over the variable. Unknown keys are
  refused, so a secret pasted in the file is refused too; errors name the key, never the value.
- Secrets (`UPDATES_SECRET`, the sign-in app, the official account's token) and where the
  process runs (`UPDATES_LISTEN`, `UPDATES_DATA_DIR`, `UPDATES_DB`) stay in the environment.
- Nothing of it is in the database or on the screen: there is no settings page. The database
  keeps only the last good copy of the file (goweb `confkit`), so a restart with a broken file
  starts on it.
- The file is read again every 30 s. The posting settings (visibility, tags, max_chars) change at
  once; the others need a restart (sign-in and the look are built at start), and
  `GET /api/v1/config` lists them as `restart_pending`. A file that does not load is refused,
  logged with the reason, and the last good one stays.
- `GET /api/v1/config` is public, like the site: the settings in force and the file's state,
  never why a file was refused.
- Without `UPDATES_CONFIG` the app runs on the variables as before. (Superseded by 0010: since
  0.12.0 settings come only from the file, and a setting variable refuses the start.)

## Consequences

The pipeline owns the settings; changing one is a commit, not a click. A changed tag applies to
the next preview, so a draft opened before the change asks to be reviewed again (its hash
changes). If registra ever grows a list that people edit, it gets the file + database merge of
the other apps.
