# Design

## Context

当前 `(merchant)` 路由组同时包含通用身份与空间页面，以及店映专属的 assets、creative、projects 和 works 页面。`/[locale]/app/**` 已存在但多数页面仍是占位实现。User API 当前提供认证、checkout、subscriptions、credits 和 AI 占位路由，workspace 相关页面仍通过 `/api/v1/workspaces/**` 访问旧客户端路径。

后端架构变更已经为历史 `merchant_users`、`workspace_memberships`、旧 AI 和 filevault 数据提供一次性转换与审计记录。前端迁移必须建立在 canonical User API 之上，并把页面入口、契约和旧业务清理分开验收。

## Goals / Non-Goals

**Goals:**

- 让通用用户端从 locale 路由进入真实认证、空间和控制台流程。
- 让 User API、OpenAPI、TypeScript client 和页面使用同一组 user 语义契约。
- 让旧认证与空间 URL 可控迁移，并清理店映业务入口。
- 保留历史数据转换证据、权限边界和可恢复回滚点。

**Non-Goals:**

- 本变更不重新实现店映创作产品。
- 本变更不把旧 creative/assets API 继续扩展为 SaaSForge 公共 API。
- 本变更不在运行时启用 legacy 与 canonical 双写。

## Decisions

### Locale 路由作为唯一用户端入口

通用页面统一放在 `app/[locale]` 下。认证和邀请入口使用 `/{locale}/login`、`/{locale}/register`、`/{locale}/join` 等路径。控制台使用 `/{locale}/app`，空间资源使用 `/{locale}/app/workspaces/[wid]`。旧认证与空间路径只保留短期 308 跳转。

### 先契约后页面

User API 按 identity/session、workspace/member/invitation、billing/credits、AI、filevault/notification 五组补齐。每组先修改 OpenAPI 源，再生成 bundle 和 TypeScript client，最后接入页面。这样可以避免把旧客户端的路径改名后继续请求不存在的 handler。

### 控制台资源统一使用 workspace-scoped canonical API

订阅、credits、AI catalog 和 AI runs 页面统一通过
`/api/v1/workspaces/{workspaceId}/...` 读取数据。订阅读取、目录列表和运行列表补充为只读 canonical 端点，已有的 credits 与 AI run 创建、详情端点继续沿用。订阅直接读取当前 `subscriptions` 与 `plans` 表，AI runs 读取 `ai_runs` 并通过 River 的 `ai.run` 任务执行。当前迁移没有独立的持久化技能版本表，目录列表使用 active AI capability 目录映射为稳定的用户端发布视图，发布技能版本的持久化模型由后续目录变更负责。

### 用户会话边界独立于后台

用户端使用 `UserBoundary`、`UserSessionScope` 和 `user` API domain。后台继续使用 AdminSession、`saasforge_admin_session` 和 admin API domain。迁移首阶段沿用现有用户端 host，完成路由和 Cookie 验证后再单独清理 merchant host 配置名。

### 旧业务入口先停流量再删除

认证与空间旧 URL 使用 locale 感知的 308 跳转并保留 returnTo 和 invitation token。assets、creative、projects、works、storyboard 和 shots 页面先从用户端导航移除，再返回受控迁移提示或 410，最后删除页面、组件、客户端和测试引用。

### 历史数据只做一次性转换

users、workspaces、AI runs 和可映射的文件记录沿用既有 canonical conversion。无法一对一映射的旧文件和作品保留在转换问题表与审计报告中，页面下线与数据删除分开执行。

## Risks / Trade-offs

- [Risk] 当前 User API 缺少 workspace 真实 handler，页面迁移后会出现可渲染但不可用的控制台 → Mitigation 先完成 workspace/member/invitation 契约和聚焦测试，再接入页面。
- [Risk] locale 页面与旧页面同时存在导致认证流程分叉 → Mitigation 旧入口只做 308，所有新链接由 locale 页面生成。
- [Risk] 旧创作数据仍被历史入口访问 → Mitigation 先移除导航和入口，再执行引用清零与受控 410 验收。
- [Risk] 当前工作区存在其他未提交改动 → Mitigation 每个迁移任务只提交本任务文件，并用路径范围核对提交内容。

## Migration Plan

1. 创建迁移 OpenSpec、page-plan 和引用清单。
2. 建立 User API workspace 基础契约与生成客户端。
3. 抽取 UserBoundary、UserSessionScope 和 locale 用户导航。
4. 迁移认证、邀请、账号、空间、团队、计费和通知页面。
5. 接入通用 AI catalog、run 和 credits 页面。
6. 添加旧认证与空间 URL 的 308，冻结旧店映业务入口。
7. 清理 merchant-only 页面、组件、客户端和测试。
8. 完成数据转换核对、Playwright 主链路和最终 `pnpm check`。

回滚时先撤回 locale 页面入口和重定向配置，恢复旧认证与空间兼容入口。历史转换记录和审计数据保留，代码删除通过迁移前提交恢复。
