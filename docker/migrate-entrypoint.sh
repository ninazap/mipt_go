#!/bin/sh
# Entrypoint контейнера migrate: применяет goose-миграции к базе из DATABASE_URL.
#
# DATABASE_URL передаётся в контейнер через docker-compose (environment)
# и раскрывается здесь, поэтому секрет не попадает в Dockerfile.
set -eu

if [ -z "${DATABASE_URL:-}" ]; then
  echo "migrate: переменная DATABASE_URL не задана" >&2
  exit 1
fi

echo "migrate: применяю миграции из /migrations"
exec goose -dir /migrations postgres "$DATABASE_URL" up
