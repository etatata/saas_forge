# OpenSpec 验收记录

## 基线

- 变更：`establish-saasforge-template`
- 当前基线提交：`a73686d`
- 记录时间：2026-11-24，Asia/Shanghai

## 已通过

- `GOCACHE=/tmp/saasforge-go-cache go list ./...`，历史领域删除后的 Go 包边界可解析。
- `pnpm --dir apps/web exec tsc --noEmit --incremental false --pretty false`，前端类型检查通过。
- `GOCACHE=/tmp/saasforge-go-cache go test ./migrations-saasforge ./internal/dbgen`，迁移与生成输入检查通过。
- `bash scripts/check-saasforge.sh`，feature boundary、SaaSForge OpenAPI、生成类型、后端聚焦测试和 Web 聚焦测试通过。
- `bash scripts/test-database.sh`，隔离 PostgreSQL 空库迁移、tenant constraint、replay/drift、rollback、并发迁移、dbgen 和 testutil 检查通过。
- `bash scripts/smoke-processes.sh`，User API、Admin API、Worker 的启动、健康检查、路由隔离、重启和关闭检查通过。
- `(cd apps/web && ./node_modules/.bin/next build --webpack)`，Next.js 生产构建通过并生成 69 个路由，覆盖 locale、用户端、后台、`llms.txt`、robots 和 sitemap。
- `openspec validate establish-saasforge-template --type change --strict --json`，变更结构校验通过。
- 已复核 `page-plan.md`、`traceability.md`、`design.md` 和 `tasks.md`，页面路由覆盖公开站、认证、用户控制台和后台入口，规范与任务保持对应，feature vertical、支付 provider/checkout/reconciliation、R2 上传、prerender、`llms.txt`、Playwright、onboarding 和外部参考实现边界均有设计或任务追踪。

## 环境限制

- 隔离 PostgreSQL、进程 smoke 和 Next.js 生产构建已通过。provider stub、邮件 outbox、R2 与完整 Playwright 业务链路仍未执行。当前根 node_modules 缺少可用的 `@playwright/test` 包内容，Next 服务器监听也受当前 sandbox 的 EPERM 限制。
- `pnpm check` 在 Corepack 解析 `pnpm@10.33.0` 时因 registry 签名和网络失败退出，未进入工程检查。

## 待完成验收

9.2 的隔离服务与 Playwright 端到端链路、9.3 的完整 `pnpm check` 需要在 Docker 和 package registry 可用的环境复验。上述失败项没有被覆盖为通过。

