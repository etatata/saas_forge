#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
go -C "$repo_root/backend" run ./cmd/check-domain-types "$@"
