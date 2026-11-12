#!/bin/sh
set -eu

# Runs only for an empty PostgreSQL data volume. Read the password from the
# environment inside psql, rather than exposing it as a command-line argument.
psql --no-psqlrc --set=ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<'SQL'
\getenv app_password MINDMAX_POSTGRES_PASSWORD
CREATE ROLE mindmax WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD :'app_password';
CREATE DATABASE mindmax OWNER mindmax;
REVOKE ALL ON DATABASE mindmax FROM PUBLIC;
\connect mindmax
ALTER SCHEMA public OWNER TO mindmax;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SQL
