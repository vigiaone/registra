#!/bin/sh
# Runs once, as the Postgres superuser, on an empty data dir (docker-entrypoint-initdb.d).
#   registra  owns the database registra; the app applies its own migrations at start
# The password goes in as a psql variable (:'pw' quotes it as a literal), never pasted into
# the SQL, so a quote or a dollar sign in it can't change the statement.
set -e
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" \
  -v pw="$REGISTRA_DB_PASSWORD" <<'SQL'
CREATE ROLE registra LOGIN PASSWORD :'pw';
CREATE DATABASE registra OWNER registra;
REVOKE ALL ON DATABASE registra FROM PUBLIC;
SQL
