# 历史模块清理记录

> historical-only

## 已删除

- 资产、创作、媒体、监控、工作流和旧 application 编排包
- 旧 merchant API、旧 worker、旧 admin/M1 命令
- 旧 billing、catalog、payment、ops、platformconfig 领域包
- 旧业务 migrations 目录和旧 filevault migration 测试
- `apps/merchant-web`、旧 transport assembly、accesspolicy 聚合和历史 browser fixture
- 依赖已删除领域包的旧 httpapi、apiserver、stage fixture 和权限测试入口

## SaaSForge 新入口

- User API 使用 `backend/cmd/user-api`
- Admin API 使用 `backend/cmd/admin-api`
- Worker 使用 `backend/cmd/saasforge-worker`
- Migration 使用 `backend/cmd/saasforge-migrate` 或 `backend/cmd/saasforge-migrate`
- 新迁移位于 `backend/migrations-saasforge`

## 现行复核入口

SaaSForge 只使用 `backend/cmd/user-api`、`backend/cmd/admin-api`、`backend/cmd/saasforge-worker` 和 `backend/migrations-saasforge`。旧 OpenAPI 根契约和历史 browser 流程保留在 Git 历史中，不作为构建或运行时入口。
