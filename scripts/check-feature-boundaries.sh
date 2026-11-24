#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

test ! -e backend/internal/application
for package in admin ai/catalog ai/execution ai/provider content credits identity/usecase notification platformruntime queue subscription/usecase workspace/usecase; do
  test -d "backend/internal/$package"
done

echo "SaaSForge feature boundaries passed"
