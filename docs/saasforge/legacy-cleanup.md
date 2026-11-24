# 历史模块清理记录

## 已删除

- 资产、创作、媒体、监控、工作流和旧 application 编排包
- 旧 merchant API、旧 worker、旧 admin/M1 命令
- 旧 billing、catalog、payment、ops、platformconfig 领域包
- 旧业务 migrations 目录和旧 filevault migration 测试

## SaaSForge 新入口

- User API 使用 `backend/cmd/api`
- Admin API 使用 `backend/cmd/admin-api`
- Worker 使用 `backend/cmd/saasforge-worker`
- Migration 使用 `backend/cmd/saasforge-migrate` 或 `backend/cmd/migrate`
- 新迁移位于 `backend/migrations-saasforge`

## 待复核

旧 apiserver、httpapi、identity runtime、accesspolicy、测试工具和旧 OpenAPI 根契约仍保留兼容源码。它们不进入 SaaSForge 专项检查入口，删除前需要完成引用盘点和安全审查。
