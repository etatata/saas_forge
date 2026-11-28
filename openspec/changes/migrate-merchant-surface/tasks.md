# Tasks

## 1. 基线与契约盘点

- [x] 1.1 建立 merchant 页面、组件、API client、OpenAPI 路径和测试引用清单，并验证清单覆盖 `rg` 搜索结果。
- [x] 1.2 更新本变更的 page-plan、traceability 和开发证据入口，并创建只包含规划文件的 Git commit。

## 2. User API 与生成契约

- [x] 2.1 实现 User API workspace 列表、创建、读取、成员和邀请端点，覆盖会话、RBAC、CSRF 和幂等测试。
- [x] 2.2 实现 User API notification、billing usage、credits、AI catalog/run 和 filevault 用户端端点，验证跨 workspace 拒绝。
- [ ] 2.3 更新 OpenAPI 源并运行 `pnpm contracts:generate`、`pnpm contracts:check`，验证生成 bundle 和 TypeScript client 新鲜。

## 3. Locale 用户端迁移

- [ ] 3.1 为 locale 认证入口接入真实登录、注册、邮箱验证、密码重置、OAuth、魔法链接和邀请流程，并通过认证聚焦测试。
- [ ] 3.2 抽取 UserBoundary、UserSessionScope、用户端导航和安全 Cookie 边界，验证 User/Admin 会话 audience 隔离。
- [ ] 3.3 迁移账号、空间、团队、计费和通知页面到 page-plan 路由，验证真实登录、成员权限和返回路径。
- [ ] 3.4 将通用控制台的订阅、credits、AI catalog 和 AI runs 页面接入 canonical API，验证错误、加载和空状态。

## 4. 兼容入口与旧业务清理

- [x] 4.1 为旧认证与空间 URL 增加 locale 感知 308，保留安全 returnTo 和 invitation token，并通过路由测试。
- [ ] 4.2 从导航、sitemap 和公开入口移除旧 assets、creative、projects、works、storyboard、shots 和 marketing 页面。
- [ ] 4.3 在确认无引用后删除 merchant-only 页面、组件、API client、生成路径和测试夹具，并通过 import 引用清零检查。

## 5. 数据与集成验收

- [ ] 5.1 核对 legacy conversion 快照、checksum、未映射文件问题和删除前恢复依据，补充迁移证据。
- [ ] 5.2 使用隔离 PostgreSQL、provider stub、R2 stub 和 mail outbox 验证邀请注册、空间权限、订阅、credits、AI run、文件和通知主链路。
- [ ] 5.3 在稳定最终基线运行 `pnpm check`、前端类型检查、Go 聚焦测试、契约检查和 Playwright，并记录失败复验。

## Workflow follow-up

- 完成全部任务和验证后，按仓库流程归档本变更。
