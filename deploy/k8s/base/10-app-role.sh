#!/bin/sh
# Runs once, on an empty data directory, as the superuser (the postgres
# image's /docker-entrypoint-initdb.d). The meals role owns its database;
# the service never holds the superuser password.
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres -v app_pw="$APP_DB_PASSWORD" <<'SQL'
CREATE ROLE meals LOGIN PASSWORD :'app_pw';
CREATE DATABASE meals OWNER meals;
REVOKE ALL ON DATABASE meals FROM PUBLIC;
GRANT CONNECT ON DATABASE meals TO meals;
SQL
