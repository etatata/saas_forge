#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
go run "$repo_root/backend/cmd/check-domain-imports/main.go" "$repo_root/backend/cmd/check-domain-imports/ownership.go" "$repo_root"
