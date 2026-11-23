#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

bash scripts/test-local-backend.sh
bash scripts/check-domain-imports.sh
bash scripts/test-domain-imports.sh
bash scripts/check-domain-types.sh
pnpm test:contracts
pnpm contracts:check
pnpm test:client
pnpm --dir apps/merchant-web test
pnpm --dir apps/merchant-web exec next typegen
pnpm --dir apps/merchant-web lint
pnpm --dir apps/merchant-web typecheck
(
  cd backend
  unformatted=$(gofmt -l cmd internal migrations)
  if [[ -n "$unformatted" ]]; then echo "$unformatted"; exit 1; fi
  go vet ./...
  go test ./...
)
bash scripts/test-database.sh
# Local restricted hosts cannot bind the auxiliary Turbopack PostCSS port.
# This invokes the existing build script with Next's supported bundler option.
pnpm --dir apps/merchant-web build --webpack
pnpm test:browser
bash scripts/smoke-processes.sh
