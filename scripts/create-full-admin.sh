#!/usr/bin/env bash
set +x
set -euo pipefail

if [[ $# -gt 1 || ${1-} == -* || ( $# -eq 1 && -z $1 ) ]]; then
  echo 'Usage: pnpm admin:create-full [email]' >&2
  exit 2
fi

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
set -a
source "$repo_root/deploy/.env.local"
set +a
export ADMIN_PROVISION_EMAIL="${1-full-admin@saasforge.test}"
export ADMIN_OPERATOR_REF="${ADMIN_OPERATOR_REF:-local-cli:$(id -un)}"

umask 077
mkdir -p "$repo_root/.local"
cred_dir=$(mktemp -d "$repo_root/.local/full-admin.XXXXXXXX")
# Enrollment is published before the database commit. Keep both files if the
# provisioner cannot confirm the commit, so the operator can recover the account.
cleanup() {
  if [[ -f "$cred_dir/authenticator.uri" ]]; then
    printf '密码文件：%s\nMFA 登记文件：%s\n' "$cred_dir/password" "$cred_dir/authenticator.uri"
  else
    rm -f -- "$cred_dir/password"
    rmdir -- "$cred_dir"
  fi
}
trap cleanup EXIT
openssl rand -base64 24 > "$cred_dir/password"
IFS= read -r ADMIN_PROVISION_PASSWORD < "$cred_dir/password"
export ADMIN_PROVISION_PASSWORD

cd "$repo_root/backend"
go run ./cmd/saasforge-admin-provision -all-permissions -enrollment-file "$cred_dir/authenticator.uri"
printf '已创建全权限管理员 %s\n' "$ADMIN_PROVISION_EMAIL"
