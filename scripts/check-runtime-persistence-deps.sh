#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root/backend"

cache_dir=/tmp/saasforge-runtime-deps-cache
tmp_dir=/tmp/saasforge-runtime-deps-tmp
mkdir -p "$cache_dir" "$tmp_dir"
deps=$(GOCACHE="$cache_dir" GOTMPDIR="$tmp_dir" go list -deps ./cmd/user-api ./cmd/admin-api ./cmd/saasforge-worker)

for forbidden in \
  saasforge.local/backend/internal/ai/store \
  saasforge.local/backend/internal/identity/store \
  saasforge.local/backend/internal/workspace/store; do
  if printf '%s\n' "$deps" | rg -x --quiet "$forbidden"; then
    echo "runtime dependency still uses legacy repository package: $forbidden" >&2
    exit 1
  fi
done

echo "runtime persistence dependencies use canonical repositories"
