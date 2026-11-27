#!/usr/bin/env bash
set -euo pipefail

case "${TEST_DATABASE_PACKAGE:-}" in
  '') database_packages=(./migrations-saasforge ./internal/database ./internal/dbgen ./internal/testutil) ;;
  ./migrations-saasforge|./internal/database|./internal/dbgen|./internal/testutil|./internal/httpapi|./internal/content/store|./internal/e2e) database_packages=("$TEST_DATABASE_PACKAGE") ;;
  *) echo 'TEST_DATABASE_PACKAGE must be empty, ./migrations-saasforge, ./internal/database, ./internal/dbgen, ./internal/testutil, ./internal/httpapi, ./internal/content/store, or ./internal/e2e' >&2; exit 2 ;;
esac
fixture_mode=${TEST_DATABASE_FIXTURE_MODE:-clone}
case "$fixture_mode" in
  clone|schema) ;;
  *) echo 'TEST_DATABASE_FIXTURE_MODE must be clone or schema' >&2; exit 2 ;;
esac
database_timeout_minutes=${TEST_DATABASE_TIMEOUT_MINUTES:-40}
case "$database_timeout_minutes" in
  [1-9]|[1-5][0-9]|60) ;;
  *) echo 'TEST_DATABASE_TIMEOUT_MINUTES must be an integer from 1 to 60' >&2; exit 2 ;;
esac
fixture_started=$SECONDS
echo "DATABASE_REGRESSION start mode=$fixture_mode"

database_command=(docker run -d)
# Concurrent schema migrations retain many relation locks until commit.
database_server=(postgres -c max_locks_per_transaction=1024)
case "${TEST_DATABASE_TMPFS:-false}" in
  false) ;;
  true)
    database_command+=(--tmpfs /var/lib/postgresql/data:rw,size=1073741824)
    database_server+=(-c max_wal_size=128MB -c min_wal_size=32MB -c checkpoint_timeout=30s)
    ;;
  *) echo 'TEST_DATABASE_TMPFS must be true or false' >&2; exit 2 ;;
esac

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
# Real decoder tests share the same fixed local image as the development adapter.
if [[ -z "${TEST_MEDIA_IMAGE:-}" ]]; then
  TEST_MEDIA_IMAGE=$(bash "$repo_root/scripts/prepare-media-validator.sh")
fi
export TEST_MEDIA_IMAGE
# The script creates and deletes only its own disposable database. No production DSN is read.
container_id=$("${database_command[@]}" \
  --label saasforge-purpose=migration-test \
  -e POSTGRES_USER=saasforge \
  -e POSTGRES_PASSWORD=local-test-only \
  -e POSTGRES_DB=saasforge \
  -p 127.0.0.1::5432 postgres:17.5-alpine "${database_server[@]}")
cleanup_database() {
  test_status=$?
  if [[ "$test_status" != 0 ]]; then
    docker inspect --format '{{json .State}}' "$container_id" >&2 || true
    docker logs --tail 80 "$container_id" >&2 || true
  fi
  if ! docker rm -fv "$container_id" >/dev/null; then
    if [[ "$test_status" == 0 ]]; then test_status=1; fi
  fi
  echo "DATABASE_REGRESSION end mode=$fixture_mode elapsed_seconds=$((SECONDS-fixture_started)) exit=$test_status"
  return "$test_status"
}
trap cleanup_database EXIT
# Optional exact ownership handoff to the browser runner for forced teardown.
if [[ -n "${TEST_DATABASE_CONTAINER_ID_FILE:-}" ]]; then
  printf '%s\n' "$container_id" > "$TEST_DATABASE_CONTAINER_ID_FILE"
fi

ready=false
for attempt in $(seq 1 60); do
  if docker exec "$container_id" pg_isready -h 127.0.0.1 -U saasforge -d saasforge >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "$ready" != true ]]; then
  echo 'Disposable PostgreSQL did not become ready' >&2
  exit 1
fi
port=$(docker port "$container_id" 5432/tcp | sed 's/.*://')
cd "$repo_root/backend"
database_url="postgres://saasforge:local-test-only@127.0.0.1:${port}/saasforge?sslmode=disable"
fixture_template=''
if [[ "$fixture_mode" == clone ]]; then
  # Both identifiers are generated here, and this connection can only target
  # the container just started above. The migration embeds the current SQL.
  fixture_template="fixture_${container_id:0:24}"
  fixture_schema=test_000000000000000000000000
  if [[ ! "$fixture_template" =~ ^fixture_[0-9a-f]{24}$ ]]; then
    echo 'Invalid disposable container identity' >&2
    exit 1
  fi
  template_started=$SECONDS
  docker exec "$container_id" psql -X -v ON_ERROR_STOP=1 -U saasforge -d saasforge \
    -c "CREATE DATABASE $fixture_template TEMPLATE template0"
  docker exec "$container_id" psql -X -v ON_ERROR_STOP=1 -U saasforge -d "$fixture_template" \
    -c "CREATE SCHEMA $fixture_schema"
  DATABASE_URL="postgres://saasforge:local-test-only@127.0.0.1:${port}/${fixture_template}?sslmode=disable&search_path=${fixture_schema}" \
    go run ./cmd/saasforge-migrate
  docker exec "$container_id" psql -X -v ON_ERROR_STOP=1 -U saasforge -d saasforge \
    -c "ALTER DATABASE $fixture_template ALLOW_CONNECTIONS false"
  echo "DATABASE_REGRESSION template_ready elapsed_seconds=$((SECONDS-template_started))"
fi
# Decoder-backed integration cases share a package and can cumulatively exceed
# twenty minutes; each scenario retains its own shorter deadlines.
TEST_DATABASE_URL="$database_url" TEST_DATABASE_TEMPLATE="$fixture_template" \
  go test "${database_packages[@]}" -count=1 "-timeout=${database_timeout_minutes}m" -v "$@"
