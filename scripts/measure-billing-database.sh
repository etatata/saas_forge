#!/usr/bin/env bash
set -euo pipefail

# Uses only the disposable container owned by test-database.sh. No caller DSN,
# business database, production migration, index or configuration is consumed.
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ -d /Applications/Docker.app/Contents/Resources/bin ]]; then
  export PATH="/Applications/Docker.app/Contents/Resources/bin:$PATH"
fi
baseline_output=${1:-"$repo_root/docs/development/evidence/2026-11-17-domain-simplification/database/run-$(date -u +%Y%m%dT%H%M%SZ)"}
baseline_stage=${2:-baseline}
case "$baseline_stage" in
  baseline|indexes|final) ;;
  *) echo 'Stage must be baseline, indexes, or final.' >&2; exit 2 ;;
esac
mkdir -p "$baseline_output"
baseline_output=$(cd "$baseline_output" && pwd)
if [[ -e "$baseline_output/raw.log" || -e "$baseline_output/environment.txt" ]]; then
  echo 'Choose a new output directory; existing measurement evidence is never overwritten.' >&2
  exit 2
fi
{
  date -u '+started_at=%Y-%m-%dT%H:%M:%SZ'
  git -C "$repo_root" rev-parse HEAD
  go version
  uname -sm
  shasum -a 256 "$repo_root/backend/internal/billing/database_baseline_test.go" "$repo_root/scripts/measure-billing-database.sh" "$repo_root/backend/migrations/0079_billing_operational_debits.sql"
  for migration in "$repo_root/backend/migrations/0111_billing_reverse_indexes.sql" "$repo_root/backend/migrations/0112_billing_set_conservation.sql"; do
    if [[ -f "$migration" ]]; then shasum -a 256 "$migration"; fi
  done
  printf 'stage=%s\nrequire_complete=%s\n' "$baseline_stage" "${BILLING_DATABASE_REQUIRE_COMPLETE:-false}"
  docker version --format 'docker_client={{.Client.Version}} docker_server={{.Server.Version}}'
  docker info --format 'docker_cpus={{.NCPU}} docker_memory_bytes={{.MemTotal}} docker_os={{.OSType}} docker_arch={{.Architecture}}'
  printf 'tmpfs=%s\n' "${TEST_DATABASE_TMPFS:-false}"
  printf 'command=bash scripts/test-database.sh -run ^TestDomainSimplificationDatabaseBaseline$ -p 1\n'
} > "$baseline_output/environment.txt" 2>&1
export BILLING_DATABASE_BASELINE=disposable-script
export BILLING_DATABASE_BASELINE_OUTPUT="$baseline_output"
export BILLING_DATABASE_BASELINE_STAGE="$baseline_stage"
export TEST_DATABASE_FIXTURE_MODE=schema
export GOCACHE=${GOCACHE:-/private/tmp/saasforge-go-architecture-review-cache}
bash "$repo_root/scripts/test-database.sh" -run '^TestDomainSimplificationDatabaseBaseline$' -p 1 2>&1 | tee "$baseline_output/raw.log"
