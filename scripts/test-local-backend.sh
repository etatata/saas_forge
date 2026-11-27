#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture/scripts" "$fixture/deploy" "$fixture/backend" "$fixture/bin"
cp "$repo_root/scripts/local-backend.sh" "$fixture/scripts/"
cat > "$fixture/deploy/.env.local" <<'CONFIG'
API_ADDR=127.0.0.1:9999
CONFIG
cat > "$fixture/bin/go" <<'GO'
#!/usr/bin/env bash
printf '%s %s\n' "${API_ADDR:-$ADMIN_API_ADDR}" "$*"
GO
chmod +x "$fixture/bin/go"
export PATH="$fixture/bin:$PATH"
[[ $(bash "$fixture/scripts/local-backend.sh" user-api) == '127.0.0.1:8080 run ./cmd/user-api' ]]
[[ $(bash "$fixture/scripts/local-backend.sh" admin-api) == '127.0.0.1:8081 run ./cmd/admin-api' ]]
[[ $(ADMIN_API_ADDR=127.0.0.1:19001 bash "$fixture/scripts/local-backend.sh" admin-api) == '127.0.0.1:19001 run ./cmd/admin-api' ]]
# Invalid/retired commands must fail before even loading the trusted local config.
printf 'exit 99\n' > "$fixture/deploy/.env.local"
for command in merchant-api unknown; do
 set +e
 bash "$fixture/scripts/local-backend.sh" "$command" >/dev/null 2>&1
 result=$?
 set -e
 [[ "$result" == 2 ]]
done
echo 'PASS local launcher selects independent addresses, forwards commands and rejects legacy/unknown commands before config loading'
