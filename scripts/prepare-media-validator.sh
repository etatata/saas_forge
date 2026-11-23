#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ -d /Applications/Docker.app/Contents/Resources/bin ]]; then
  export PATH="/Applications/Docker.app/Contents/Resources/bin:$PATH"
fi
media_id_file=$(mktemp)
trap 'rm -f "$media_id_file"' EXIT
# Only this small build context is sent to Docker; the repository .env is excluded.
docker build --iidfile "$media_id_file" "$repo_root/deploy/media-validator" >&2
media_id=$(cat "$media_id_file")
if [[ ! "$media_id" =~ ^sha256:[0-9a-f]{64}$ ]]; then
  echo 'Media validator build did not return a fixed image ID' >&2
  exit 1
fi
echo "$media_id"
