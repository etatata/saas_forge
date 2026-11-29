# Tasks

## 1. Planning and contract baseline

- [x] 1.1 建立 user identity、user surface 和 user admin 规范，并记录 active source 清零边界。
- [x] 1.2 将主 OpenAPI 契约迁移到 user 语义，合并重复 SaaSForge 契约入口并更新生成链。

## 2. Canonical data and backend identity

- [x] 2.1 新增 canonical user profile、avatar、status、security version 和 session security migration，并同步两套 migration 镜像。
- [x] 2.2 将 identity domain、store、ports、workspace authorization 和配置从 merchant 改为 user，失效旧 session/challenge。
- [x] 2.3 保留并改名 Admin 用户与 workspace 管理能力，迁移权限、路径、类型和审计行为。

## 3. Frontend and runtime configuration

- [x] 3.1 将前端 surface、session event、auth boundary、sidebar、api-client 和 locale 页面改为 user 语义。
- [x] 3.2 删除 `(merchant)` 路由组、兼容组件和旧 URL 跳转，清理当前 merchant/店映文案。
- [x] 3.3 将 USER_ORIGIN、USER_BACKEND_URL、USER_DB_MAX_OPEN_CONNS 和 user-api 接入部署、脚本和连接池。

## 4. Cleanup and verification

- [x] 4.1 删除 legacy merchant runtime/store 查询、重复生成类型和 active merchant imports，保留 historical-only 证据。
- [x] 4.2 运行迁移、身份、HTTP、Admin、前端、契约和配置聚焦测试，并记录失败复验。
- [x] 4.3 在最终基线运行 `pnpm check` 和 active source 清零检查，更新验证证据。

## 5. Generic SaaS baseline convergence

- [x] 5.1 补充注册页、用户控制台、Admin 入口和垂直页面退役状态的 page-plan 映射，并验证每个页面条目包含稳定标识、端、路由和适用范围。
- [x] 5.2 统一 `open` 与 `invite` 注册策略，接通公开注册页面、User API、api-client、邮箱验证、CSRF、幂等和 workspace 初始化，并验证公开注册、邀请注册、未验证登录和重复提交场景。
- [x] 5.3 从 active baseline 清理视频、营销、分镜、镜头、作品复核、系统媒体资产和视频任务的用户端与 Admin 页面、导航和重复 `/admin` 入口，并通过路由和页面聚焦测试。
- [x] 5.4 清理垂直 OpenAPI 路径、schema、生成类型、provider registry、运营参数和默认配置，改为 provider-neutral 能力目录并运行 `pnpm contracts:generate` 与 `pnpm contracts:check`。
- [ ] 5.5 将品牌、定价、locale、SEO 和 provider 默认值接入站点或平台配置，保留 SaaSForge 默认配置并通过公开页面、sitemap、客户端和配置测试。
- [ ] 5.6 扩展 active source 清零检查，覆盖 merchant、店映、video、marketing、storyboard、product-still 和 bailian，区分 historical-only 证据，并在修复后运行完整 `pnpm check` 和聚焦门禁。

## Workflow follow-up

- 完成全部任务和验证后，按仓库流程归档本变更。
