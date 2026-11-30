#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

bash scripts/check-feature-boundaries.sh
bash scripts/check-runtime-persistence-deps.sh
node scripts/check-user-domain-clean.mjs

echo "Checking OpenAPI"
node_modules/.bin/redocly lint contracts/openapi/root.yaml
node --test scripts/contracts-generic-surface.test.mjs

echo "Checking generated schema"
node_modules/.bin/openapi-typescript contracts/openapi/root.yaml \
  -o packages/api-client/src/schema.d.ts --check

echo "Checking SaaSForge backend"
(cd backend && GOCACHE=/tmp/saasforge-go-cache go test \
  ./cmd/user-api ./cmd/admin-api ./cmd/saasforge-worker \
  ./cmd/saasforge-migrate ./cmd/saasforge-admin-provision \
  ./migrations-saasforge ./internal/database ./internal/dbgen \
  ./internal/admin/usecase ./internal/ai/catalog ./internal/ai/provider \
  ./internal/bootstrap ./internal/content ./internal/credits ./internal/credits/store \
  ./internal/filevault ./internal/i18n ./internal/identity/infra \
  ./internal/identity/usecase ./internal/httpapi/... ./internal/notification ./internal/notification/store \
  ./internal/payment/... \
  ./internal/platformruntime ./internal/queue ./internal/subscription \
  ./internal/subscription/usecase)

echo "Checking SaaSForge web"
(cd packages/api-client && ../../node_modules/.bin/tsc --noEmit --incremental false --pretty false -p tsconfig.json)
(cd apps/web && ./node_modules/.bin/tsc --noEmit --incremental false --pretty false)
(cd apps/web && node --experimental-strip-types --test test/*.test.ts)

echo "Checks passed"
