#!/usr/bin/env bash
set -euo pipefail

# Opt-in experiment only. The delegated script creates/removes its own container
# and supplies its own test DSN; no caller/business database is consumed.
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 1 ]]; then
  echo 'Usage: bash scripts/measure-test-database.sh <new-output-directory>' >&2
  exit 2
fi
probe_output=$1
if [[ -e "$probe_output" || -L "$probe_output" ]]; then
  echo 'Choose a new output directory; existing measurement evidence is never overwritten.' >&2
  exit 2
fi
mkdir "$probe_output"
probe_output=$(cd "$probe_output" && pwd)
finish_probe() {
  probe_status=$?
  printf '%s\n' "$probe_status" > "$probe_output/exit-code.txt"
  date -u '+finished_at=%Y-%m-%dT%H:%M:%SZ' > "$probe_output/finished.txt"
  return "$probe_status"
}
trap finish_probe EXIT
if [[ -d /Applications/Docker.app/Contents/Resources/bin ]]; then
  export PATH="/Applications/Docker.app/Contents/Resources/bin:$PATH"
fi
export GOCACHE=${GOCACHE:-/private/tmp/saasforge-go-architecture-review-cache}
export GOMAXPROCS=${GOMAXPROCS:-2}
export GOFLAGS=-p=1
{
  date -u '+started_at=%Y-%m-%dT%H:%M:%SZ'
  git -C "$repo_root" rev-parse HEAD
  go version
  uname -sm
  shasum -a 256 "$repo_root/scripts/measure-test-database.sh" "$repo_root/scripts/test-database.sh" "$repo_root/backend/internal/testutil/database_clone_probe_test.go" "$repo_root/backend/internal/database/migrate.go" "$repo_root"/backend/migrations/*.sql
  docker version --format 'docker_client={{.Client.Version}} docker_server={{.Server.Version}}'
  docker info --format 'docker_cpus={{.NCPU}} docker_memory_bytes={{.MemTotal}} docker_os={{.OSType}} docker_arch={{.Architecture}}'
  printf 'tmpfs=%s\nGOCACHE=%s\nGOMAXPROCS=%s\nGOFLAGS=%s\n' "${TEST_DATABASE_TMPFS:-false}" "$GOCACHE" "$GOMAXPROCS" "$GOFLAGS"
  printf 'command=bash scripts/test-database.sh -run ^TestDatabaseCloneProbe$ -p 1 -timeout=5m\n'
  printf 'media_execution=none; database structure/transaction probe only\n'
} > "$probe_output/environment.txt" 2>&1
unset DATABASE_URL TEST_DATABASE_URL
export TEST_DATABASE_PACKAGE=''
export TEST_DATABASE_FIXTURE_MODE=schema
export TEST_DATABASE_CLONE_PROBE=disposable-script
export TEST_DATABASE_CLONE_OUTPUT="$probe_output"
export TEST_DATABASE_CONTAINER_ID_FILE="$probe_output/database-container-id.txt"
# No decoder tests are selected; avoid an unrelated image build in this probe.
export TEST_MEDIA_IMAGE=unused-by-database-clone-probe
bash "$repo_root/scripts/test-database.sh" -run '^TestDatabaseCloneProbe$' -p 1 -timeout=5m 2>&1 | tee "$probe_output/raw.log"
