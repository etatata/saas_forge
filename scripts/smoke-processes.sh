#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
build_dir=$(mktemp -d)
containers=()
cleanup() {
	for container in "${containers[@]}"; do
		docker rm -f "$container" >/dev/null 2>&1 || true
	done
	rm -rf "$build_dir"
}
trap cleanup EXIT

case $(docker info --format '{{.Architecture}}') in
	aarch64|arm64) build_arch=arm64 ;;
	x86_64|amd64) build_arch=amd64 ;;
	*) echo 'Unsupported Docker architecture' >&2; exit 1 ;;
esac

cd "$repo_root/backend"
for command in user-api admin-api saasforge-worker; do
	CGO_ENABLED=0 GOOS=linux GOARCH="$build_arch" go build -o "$build_dir/$command" "./cmd/$command"
done

for command in user-api admin-api saasforge-worker; do
	case "$command" in
		user-api) address_env=(-e API_ADDR=0.0.0.0:8080) ;;
		admin-api) address_env=(-e ADMIN_API_ADDR=0.0.0.0:8080) ;;
		saasforge-worker) address_env=() ;;
	esac
	if [[ ${#address_env[@]} -gt 0 ]]; then
		container=$(docker run -d --read-only --cap-drop=ALL \
			--mount "type=bind,source=$build_dir/$command,target=/app/service,readonly" \
			"${address_env[@]}" --entrypoint /app/service debian:bookworm-slim)
	else
		container=$(docker run -d --read-only --cap-drop=ALL \
			--mount "type=bind,source=$build_dir/$command,target=/app/service,readonly" \
			--entrypoint /app/service debian:bookworm-slim)
	fi
	containers+=("$container")

	for attempt in $(seq 1 15); do
		if [[ $(docker inspect --format '{{.State.Status}}' "$container") == exited ]]; then
			break
		fi
		sleep 1
	done
	[[ $(docker inspect --format '{{.State.Status}}' "$container") == exited ]]
	[[ $(docker inspect --format '{{.State.ExitCode}}' "$container") != 0 ]]
	[[ $(docker logs "$container" 2>&1) == *'DATABASE_URL is required'* ]]
done

echo 'PASS User API, Admin API and Worker fail fast when DATABASE_URL is missing'
