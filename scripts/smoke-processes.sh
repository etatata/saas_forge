#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
build_dir=$(mktemp -d)
containers=()
cleanup() {
 for c in "${containers[@]}"; do docker rm -f "$c" >/dev/null; done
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
# Disposable processes receive neither secrets nor a business database.
for command in user-api admin-api; do
 address_env=(-e API_ADDR=0.0.0.0:8080)
 if [[ "$command" == admin-api ]]; then address_env=(-e ADMIN_API_ADDR=0.0.0.0:8080); fi
 c=$(docker run -d --read-only --cap-drop=ALL --mount "type=bind,source=$build_dir/$command,target=/app/api,readonly" "${address_env[@]}" -e GIN_MODE=release -p 127.0.0.1::8080 --entrypoint /app/api debian:bookworm-slim)
 containers+=("$c")
done
user_port=$(docker port "${containers[0]}" 8080/tcp | sed 's/.*://')
admin_port=$(docker port "${containers[1]}" 8080/tcp | sed 's/.*://')
for port in "$user_port" "$admin_port"; do
 healthy=false
 for attempt in $(seq 1 30); do
  if curl -fsS --max-time 2 "http://127.0.0.1:$port/api/v1/health/live" >/dev/null 2>&1; then healthy=true;break;fi
  sleep 1
 done
 [[ "$healthy" == true ]] || { echo 'API liveness failed' >&2;exit 1; }
 [[ $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/api/v1/health/ready") == 503 ]]
done
[[ $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$user_port/api/v1/admin/auth/csrf") == 404 ]]
[[ $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$admin_port/api/v1/auth/csrf") == 404 ]]
for i in 0 1; do
 docker stop --time 5 "${containers[$i]}" >/dev/null
 [[ $(docker inspect --format '{{.State.ExitCode}}' "${containers[$i]}") == 0 ]]
 [[ $(docker logs "${containers[$i]}" 2>&1) == *'"event":"process.stopped"'* ]]
 if [[ $i == 0 ]]; then
  curl -fsS --max-time 2 "http://127.0.0.1:$admin_port/api/v1/health/live" >/dev/null
  docker start "${containers[0]}" >/dev/null
  user_port=$(docker port "${containers[0]}" 8080/tcp | sed 's/.*://')
  restarted=false
  for attempt in $(seq 1 30); do
   if curl -fsS --max-time 2 "http://127.0.0.1:$user_port/api/v1/health/live" >/dev/null 2>&1; then restarted=true;break;fi
   sleep 1
  done
  [[ "$restarted" == true ]]
 else
  curl -fsS --max-time 2 "http://127.0.0.1:$user_port/api/v1/health/live" >/dev/null
 fi
done
echo 'PASS user/admin independent startup, liveness, unready bootstrap, foreign route 404, shutdown and peer survival'
c=$(docker run -d --read-only --cap-drop=ALL --mount "type=bind,source=$build_dir/saasforge-worker,target=/app/worker,readonly" --entrypoint /app/worker debian:bookworm-slim)
containers+=("$c")
ready=false
for attempt in $(seq 1 30); do
 if [[ $(docker logs "$c" 2>&1) == *'"event":"process.bootstrap_unconfigured"'* ]]; then ready=true;break;fi
 sleep 1
done
[[ "$ready" == true ]]
[[ $(docker logs "$c" 2>&1) == *'"event":"workflow.unconfigured"'* ]]
[[ $(docker logs "$c" 2>&1) == *'"event":"mail.unconfigured"'* ]]
docker stop --time 5 "$c" >/dev/null
[[ $(docker inspect --format '{{.State.ExitCode}}' "$c") == 0 ]]
[[ $(docker logs "$c" 2>&1) == *'"event":"process.stopped"'* ]]
echo 'PASS independent worker bootstrap and shutdown; email and workflow separately unconfigured'
