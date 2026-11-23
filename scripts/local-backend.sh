#!/usr/bin/env bash
# Load only the dedicated local backend configuration; never the repository .env.
set +x
set -euo pipefail
local_command=${1:-merchant-api}
if [[ $# -gt 0 ]]; then shift; fi
case "$local_command" in
  api) echo 'Mixed API retired; run merchant-api and admin-api separately.' >&2; exit 2 ;;
  merchant-api|admin-api|worker|migrate|invite|admin|system-asset) ;;
  *) echo 'Usage: bash scripts/local-backend.sh [merchant-api|admin-api|worker|migrate|invite|admin|system-asset] [arguments...]' >&2; exit 2 ;;
esac
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
local_config="$repo_root/deploy/.env.local"
if [[ ! -f "$local_config" ]]; then
  echo 'Missing deploy/.env.local; follow docs/development/identity-access.md. Do not source the repository .env.' >&2
  exit 1
fi
set -a
source "$local_config"
set +a
# Never let the old shared API_ADDR bind both commands to 8080.
case "$local_command" in
 merchant-api) export API_ADDR="${MERCHANT_API_ADDR:-127.0.0.1:8080}" ;;
 admin-api) export API_ADDR="${ADMIN_API_ADDR:-127.0.0.1:8081}" ;;
esac
cd "$repo_root/backend"
exec go run "./cmd/$local_command" "$@"
