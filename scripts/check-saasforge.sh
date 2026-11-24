#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

bash scripts/check-feature-boundaries.sh

echo "Checking SaaSForge OpenAPI"
node_modules/.bin/redocly lint contracts/openapi/saasforge-root.yaml

echo "Checking SaaSForge generated schema"
node_modules/.bin/openapi-typescript contracts/openapi/saasforge-root.yaml \
  -o packages/api-client/src/saasforge-schema.d.ts --check

echo "Checking SaaSForge backend"
(cd backend && GOCACHE=/tmp/saasforge-go-cache go test \
  ./cmd/api ./cmd/admin-api ./cmd/user-api ./cmd/saasforge-admin-api \
  ./cmd/saasforge-worker ./cmd/saasforge-migrate ./cmd/migrate \
  ./migrations-saasforge \
  ./internal/admin/usecase ./internal/ai/catalog ./internal/ai/provider \
  ./internal/content ./internal/credits ./internal/filevault \
  ./internal/i18n ./internal/identity/usecase ./internal/notification \
  ./internal/platformruntime ./internal/queue ./internal/subscription \
  ./internal/subscription/usecase)

echo "Checking SaaSForge web"
(cd packages/api-client && ../../node_modules/.bin/tsc --noEmit --incremental false --pretty false -p tsconfig.json)
(cd apps/web && ./node_modules/.bin/tsc --noEmit --incremental false --pretty false)
(cd apps/web && node --experimental-strip-types --test test/i18n.test.ts test/messages.test.ts test/format.test.ts test/admin-nav.test.ts)

echo "SaaSForge checks passed"
