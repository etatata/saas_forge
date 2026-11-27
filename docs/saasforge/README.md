# SaaSForge 运行指南

## 本地启动

1. 复制 `.env.saasforge.example` 并填写本地服务配置。
2. 启动 PostgreSQL、User API、Admin API、Worker 和 Next.js。
3. 只通过显式 migration 命令初始化数据库。

```bash
docker compose -f docker-compose.saasforge.yml up -d postgres
DATABASE_URL='postgres://saasforge:saasforge@localhost:5432/saasforge?sslmode=disable' go run ./backend/cmd/saasforge-migrate
go run ./backend/cmd/user-api
go run ./backend/cmd/admin-api
go run ./backend/cmd/saasforge-worker
pnpm --dir apps/web dev
```

## 检查

```bash
bash scripts/check-saasforge.sh
```

检查覆盖 SaaSForge OpenAPI、生成 TypeScript schema、Go 核心模块、River job contracts、locale 消息和 Next.js 类型。

## 迁移

SaaSForge 新迁移位于 `backend/migrations-saasforge`。`cmd/saasforge-migrate` 与 `cmd/saasforge-migrate` 都只执行该基线。API 和 Worker 启动不会隐式执行迁移。

## 服务边界

- User API 使用 `cmd/user-api`，默认监听 `API_ADDR`。
- Admin API 使用 `cmd/admin-api`，默认监听 `ADMIN_API_ADDR`。
- Worker 使用 `cmd/saasforge-worker`，任务类型由 `internal/queue` 注册。
- AI 供应商为 OpenRouter、Replicate 和 fal.ai。
- 私有对象使用 workspace-scoped R2 key 和短期签名地址。
