# 后端架构收敛维护指南

## 运行时数据库

生产 API 和 Worker 使用 PostgreSQL、`pgxpool.Pool` 和 `pgx.Tx`。迁移只从 `backend/migrations-saasforge` 执行。启动前需要设置 `DATABASE_URL`，OAuth 生产配置需要设置 `OAUTH_REDIRECT_ALLOWLIST`，支付回调需要设置 `STRIPE_WEBHOOK_SECRET`。

## 组合根

`backend/internal/bootstrap` 创建 identity、credits、notification、content、admin、payment 和 provider adapter。`platformruntime` 管理进程生命周期、readiness、HTTP server 和 River client。User API、Admin API 与 callback handler 位于 `backend/internal/httpapi`。

## 变更检查

```bash
(cd backend && GOCACHE=/tmp/saasforge-go-cache go vet ./internal/...)
(cd backend && GOCACHE=/tmp/saasforge-go-cache go test ./migrations-saasforge ./internal/dbgen)
GOCACHE=/tmp/saasforge-go-cache bash scripts/check-domain-imports.sh
GOCACHE=/tmp/saasforge-go-cache bash scripts/check-domain-types.sh
openspec validate backend-architecture-convergence --strict
```

完整门禁还需要可用的 package registry、隔离 PostgreSQL 和允许本地监听的运行环境。失败记录追加到 `docs/saasforge/evidence/`，不覆盖历史证据。
