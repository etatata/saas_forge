# Tasks

## 1. Planning and contract baseline

- [x] 1.1 建立 user identity、user surface 和 user admin 规范，并记录 active source 清零边界。
- [ ] 1.2 将主 OpenAPI 契约迁移到 user 语义，合并重复 SaaSForge 契约入口并更新生成链。

## 2. Canonical data and backend identity

- [ ] 2.1 新增 canonical user profile、avatar、status、security version 和 session security migration，并同步两套 migration 镜像。
- [ ] 2.2 将 identity domain、store、ports、workspace authorization 和配置从 merchant 改为 user，失效旧 session/challenge。
- [ ] 2.3 保留并改名 Admin 用户与 workspace 管理能力，迁移权限、路径、类型和审计行为。

## 3. Frontend and runtime configuration

- [ ] 3.1 将前端 surface、session event、auth boundary、sidebar、api-client 和 locale 页面改为 user 语义。
- [ ] 3.2 删除 `(merchant)` 路由组、兼容组件和旧 URL 跳转，清理当前 merchant/店映文案。
- [ ] 3.3 将 USER_ORIGIN、USER_BACKEND_URL、USER_DB_MAX_OPEN_CONNS 和 user-api 接入部署、脚本和连接池。

## 4. Cleanup and verification

- [ ] 4.1 删除 legacy merchant runtime/store 查询、重复生成类型和 active merchant imports，保留 historical-only 证据。
- [ ] 4.2 运行迁移、身份、HTTP、Admin、前端、契约和配置聚焦测试，并记录失败复验。
- [ ] 4.3 在最终基线运行 `pnpm check` 和 active source 清零检查，更新验证证据。

## Workflow follow-up

- 完成全部任务和验证后，按仓库流程归档本变更。
