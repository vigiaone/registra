#!/bin/sh
# Runs once, as the Postgres superuser, on an empty data dir (docker-entrypoint-initdb.d).
#   registra  owns the database registra; the app applies its own migrations at start
set -e
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<SQL
CREATE ROLE registra LOGIN PASSWORD '${REGISTRA_DB_PASSWORD}';
CREATE DATABASE registra OWNER registra;
REVOKE ALL ON DATABASE registra FROM PUBLIC;
SQL
