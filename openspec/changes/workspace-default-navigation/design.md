# Design

## Context

当前用户端无空间入口由 `WorkspaceConsoleEntry` 调用 workspace 列表并展示空间卡片。空间级页面依赖 URL 中的 workspace id，由 User session boundary 复核会话和成员关系。后端 `EnsureWorkspace` 已经在事务内实现默认空间读取、最早可访问空间回退和个人空间初始化，用户表已有 `default_workspace_id`。现有空间设置页可以读取和切换空间，但切换只改变前端地址，没有更新默认空间偏好。

认证组件、OAuth 回调和魔法链接各自处理完成后的地址，用户侧边栏也直接使用当前页面的 workspace id。设计需要把默认解析结果同时提供给认证回调、无空间入口和侧边栏，并保持 workspace-scoped API 的权限边界。

## Goals / Non-Goals

**Goals:**

- 复用现有默认空间事务语义，向 User API 暴露稳定的解析和设置能力。
- 让认证完成和无空间控制台入口进入默认空间的 canonical URL。
- 让用户端工作区菜单统一使用默认空间，空间设置承担空间切换和默认偏好更新。
- 保持现有会话、CSRF、成员角色和跨空间拒绝行为。
- 为 API、客户端、页面和认证链路提供可自动化验证的边界。

**Non-Goals:**

- 不新增用户或空间表字段，不重建已有默认空间迁移逻辑。
- 不改变 workspace-scoped 资源 API 的授权模型。
- 不删除团队页面或团队 API，仅移除用户端导航入口。
- 不改变账号与安全页面的用户级范围。

## Decisions

### Reuse the existing resolver and add a preference write operation

运行时预检确认，历史 workspace service 已实现完整回退语义，当前 `platformruntime` 装配的 `workspace/repository.CanonicalStore` 只取最早成员空间。本变更在当前 pgx 事务中落实相同语义，沿用 `users.default_workspace_id` 与 `workspace_members`。

保留 `POST /api/v1/workspaces/ensure` 作为默认空间解析入口。它继续负责读取有效默认空间、修复失效指针、选择最早可访问空间和初始化个人空间。新增 `POST /api/v1/workspaces/default`，输入 `workspaceId`，事务内复核当前用户成员关系后更新 `default_workspace_id` 并返回目标空间。写请求沿用 User session、来源校验和 CSRF。

选择复用 `ensure` 是因为它已经覆盖缺省空间和并发初始化。单独实现前端列表排序或在页面中读取用户表会形成第二套回退规则。设置默认空间使用独立写操作，是为了区分幂等解析和用户主动修改偏好。

### Share one client-side default workspace context

在受保护用户树中建立默认空间上下文。上下文在用户会话有效后调用一次 `workspaceAPI.ensure`，缓存 workspace id 和基础信息，向无空间入口、UserSidebar 和认证完成后的跳转 helper 提供解析结果。请求取消、会话变化和页面卸载时清理上下文，避免跨用户复用。

选择共享上下文是因为当前 Next 页面只通过 Cookie 存在性执行服务端会话前置检查，服务端页面没有现成的 User API 事务客户端。每个页面单独调用 `ensure` 会产生重复请求和导航竞态。服务端重定向需要额外转发会话 Cookie、CSRF 和 User API 地址，暂不作为首阶段实现路径。

### Canonicalize unscoped routes in the client gate

`/[locale]/app`、`/app/ai`、`/app/ai/runs`、`/app/credits` 和 `/app/billing` 保留兼容入口，由默认空间 gate 解析后用客户端路由替换当前历史项并进入对应的 `/app/workspaces/{wid}/...` 页面。入口在解析期间展示可重试状态，成功后不再渲染空间卡片列表。默认首页使用空间 AI 目录，因为当前路由树没有 workspace 根页面。

认证完成后的密码登录、OAuth 和魔法链接共用同一个默认入口 helper。没有有效 `returnTo` 时进入默认空间 AI 目录。合法的同 locale 深层 `returnTo` 继续保留，由目标页面现有 UserBoundary 和成员检查负责最终授权。浏览器从 User API 的 OAuth start 取得绑定一次性 state 和 S256 challenge 的授权地址。授权端点、客户端 ID 与现有身份交换适配器由部署方按 provider 配置。浏览器验收使用本地受控身份提供方。

### Keep settings context separate from menu target

UserSidebar 接收共享的默认 workspace id。控制台、AI、Credits、通知、账单和控制台首页链接都使用默认空间。空间设置链接在普通页面指向默认空间设置，在设置页面保留当前 workspace 上下文，以便用户在设置页选择其他空间。选择完成后先调用默认空间写操作，再导航到目标空间设置页。

账号与安全继续链接到用户级页面。侧边栏和空间设置内部导航移除“团队与访问”，团队路由及其服务端权限校验继续保留，直接 URL 访问按现有规则处理。

### Keep generated contracts authoritative

先修改 User API OpenAPI 源契约，再运行契约生成命令更新 bundle、TypeScript schema 和 workspace client。后端 handler 只做协议适配，默认空间选择、成员校验和事务由 workspace service 承担。客户端只消费生成类型和现有 `siteJSON` CSRF 机制。

## Risks / Trade-offs

- [Risk] 客户端 gate 在首次进入时会出现短暂解析状态 → Mitigation 使用受控 loading 状态、缓存一次解析结果，并在登录成功后直接执行同一 helper。
- [Risk] 页面在默认解析期间被刷新或会话切换 → Mitigation 绑定 AbortController 和用户 session scope，解析结果只对当前用户生效。
- [Risk] 用户保存设置时默认空间刚好失去成员关系 → Mitigation 后端事务重新检查成员关系并返回稳定授权错误，前端保留当前设置页面状态。
- [Risk] 旧链接仍携带无空间入口 → Mitigation 保留入口并 canonical replace 到 workspace-scoped URL，避免破坏书签和认证 returnTo。
- [Risk] 团队入口隐藏后用户无法发现该页面 → Mitigation 保留受权限保护的直接路由和现有审计行为，后续若要彻底下线另建变更。

## Migration Plan

1. 更新 OpenAPI 源契约、User API 默认空间接口和生成客户端。
2. 添加默认空间上下文、无空间入口 gate 和认证完成后的默认跳转。
3. 调整 UserSidebar、空间设置切换和团队入口显示。
4. 运行后端默认解析与权限测试、客户端状态测试、路由和认证流程测试。
5. 通过聚焦检查后运行最终 `pnpm check`，再按仓库规则提交任务级 Git commit。

回滚时先恢复用户端入口和认证跳转，再撤回默认空间写接口的调用。已有 `default_workspace_id` 数据保持兼容，后端现有 `EnsureWorkspace` 和成员移除回退逻辑无需回滚。
