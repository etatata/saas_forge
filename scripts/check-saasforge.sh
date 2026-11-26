#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

bash scripts/check-feature-boundaries.sh
bash scripts/check-runtime-persistence-deps.sh

echo "Checking SaaSForge OpenAPI"
node_modules/.bin/redocly lint contracts/openapi/saasforge-root.yaml

echo "Checking SaaSForge generated schema"
node_modules/.bin/openapi-typescript contracts/openapi/saasforge-root.yaml \
  -o packages/api-client/src/saasforge-schema.d.ts --check

echo "Checking SaaSForge backend"
(cd backend && GOCACHE=/tmp/saasforge-go-cache go test \
  ./cmd/user-api ./cmd/admin-api ./cmd/saasforge-worker \
  ./cmd/saasforge-migrate \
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
(cd apps/web && node --experimental-strip-types --test test/i18n.test.ts test/messages.test.ts test/format.test.ts test/admin-nav.test.ts)

echo "SaaSForge checks passed"
