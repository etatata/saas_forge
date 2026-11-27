# Proposal

## Why

`apps/web/app/(merchant)` 仍承载店映专属的资产、创作、分镜、项目和作品流程，同时通用身份与空间页面仍依赖 merchant 命名。SaaSForge 已将用户端规范收敛到 `/{locale}/...`，需要完成入口、会话、User API 和旧业务边界的迁移，避免页面路径迁移后继续调用旧契约。

## What Changes

- **BREAKING** 将通用认证、账号、空间、团队、计费和通知页面迁移到 locale 用户控制台。
- 新增 locale 认证页面和用户控制台的空间级页面映射。
- 建立 User API 的 workspace、member、invitation、notification 和 filevault 用户端契约，并更新 OpenAPI 生成物。
- 将前端会话、surface、API client 和边界组件从 merchant 语义迁移到 user 语义。
- **BREAKING** 冻结并移除店映专属的 assets、creative、projects、works、storyboard、shots 和 marketing 请求入口。
- 为认证与空间旧 URL 提供带 locale、returnTo 和 invitation token 的兼容跳转。
- 使用 canonical users、workspaces、AI runs 和 filevault 转换证据处理历史数据，不启用运行时双写。
- 增加真实登录、空间权限、CSRF、契约生成和旧入口下线验收。

## Capabilities

### New Capabilities

- `localized-user-surface`: 提供 locale 用户端路由、用户会话边界、空间级导航和通用控制台页面。
- `user-api-surface`: 提供用户端 workspace、member、invitation、notification、billing、credits、AI 和 filevault 的稳定契约。
- `merchant-surface-retirement`: 管理旧 merchant URL 兼容跳转、店映业务入口下线和历史数据保留边界。

### Modified Capabilities

- 无。当前仓库的用户端能力只在活动变更中维护，本变更建立迁移后的行为契约。

## Impact

- 前端影响 `apps/web/app`、`apps/web/components/auth`、用户端导航、`apps/web/lib/surface.ts`、`apps/web/lib/api-proxy.ts` 和 `packages/api-client`。
- 后端影响 `backend/internal/httpapi/user`、workspace 与 identity 的 User API 端口、OpenAPI 源契约和生成客户端。
- 文档影响本变更的 page-plan、traceability、开发指南和迁移证据。
- 运行时继续使用 `saasforge_session` 与独立的 `saasforge_admin_session`，认证 Cookie 的主责和 audience 保持隔离。
