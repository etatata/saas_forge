# Spec Delta

## Purpose

让公开页面、用户端和后台使用统一的首段 locale 路径，同时安全迁移已有后台地址，保持 Host、认证、权限和 API 路径边界稳定。

## ADDED Requirements

### Requirement: Unified locale-prefixed routes

公开页面、用户端和后台页面 MUST 使用 `/{locale}/...` 的首段 locale。后台 canonical 路径 MUST 使用 `/{locale}/admin/...`，支持的 locale MUST 为 `zh-CN` 和 `en-US`。

#### Scenario: Open an English admin page
- **WHEN** 管理员访问 Admin Host 的 `/en-US/admin/users`
- **THEN** 系统渲染英文后台用户页面，并将当前页面识别为 Admin surface

#### Scenario: Open an English user page
- **WHEN** 用户访问 User Host 的 `/en-US/app`
- **THEN** 系统渲染英文用户控制台，并将当前页面识别为 User surface

#### Scenario: Reject an unsupported locale
- **WHEN** 页面路径包含未启用的 locale
- **THEN** 系统拒绝该请求或返回明确的路由错误，并且不进入任意 surface 的页面渲染

### Requirement: Legacy admin URL migration

旧的 `/admin/{locale}/...`、无 locale `/admin/...` 和 Admin Host 根入口 MUST 重定向到新的 locale-first canonical 路径。重定向 MUST 使用 308，并保留经过验证的查询参数。

#### Scenario: Redirect a localized legacy path
- **WHEN** 用户访问 `/admin/en-US/users`
- **THEN** 系统返回 308 并定位到 `/en-US/admin/users`

#### Scenario: Redirect a legacy root
- **WHEN** 用户访问 Admin Host 的 `/admin`
- **THEN** 系统返回 308 并定位到 `/zh-CN/admin`

#### Scenario: Preserve safe query parameters
- **WHEN** 旧 Admin URL 携带 token、筛选参数和同源安全 `returnTo`
- **THEN** 重定向保留允许的参数，并把 `returnTo` 规范化为新的 locale-first 路径

### Requirement: Surface and API boundaries

User Host MUST 只允许公开页面和用户端路径。Admin Host MUST 只允许 locale-first Admin 页面和 `/api/v1/admin/**`。页面 locale 前缀 MUST NOT 被加入 User API 或 Admin API 路径。

#### Scenario: Reject admin page on User Host
- **WHEN** 用户通过 User Host 访问 `/en-US/admin/users`
- **THEN** 系统拒绝请求且不创建或读取 Admin 页面上下文

#### Scenario: Preserve admin API path
- **WHEN** Admin API 客户端访问 `/api/v1/admin/users`
- **THEN** 系统按现有 Admin API surface 转发请求，路径中不要求 locale

### Requirement: Isolated locale layouts

统一 locale 路由 MUST 让用户端和后台分别拥有自己的 session、导航、权限和 Provider 边界。后台页面 MUST NOT 继承用户端 workspace session 或用户端导航。

#### Scenario: Render an admin page without user context
- **WHEN** 已登录 Admin session 的管理员访问 `/{locale}/admin`
- **THEN** 页面使用 Admin session 和权限上下文，并且不要求 User session 或 workspace 权限

#### Scenario: Render a user page without admin context
- **WHEN** 已登录 User session 的用户访问 `/{locale}/app`
- **THEN** 页面使用 User session 和 workspace 上下文，并且不读取 Admin 权限上下文

### Requirement: Authentication return paths

Admin 登录、激活、验证邮箱和重置密码流程 MUST 使用新的 locale-first URL。`returnTo` MUST 只允许同源、允许的 User 或 Admin 页面路径，并在旧路径输入时规范化为新路径。

#### Scenario: Return to a localized admin page after login
- **WHEN** 未认证管理员访问 `/en-US/admin/users`
- **THEN** 系统跳转到 `/en-US/admin/login`，登录成功后返回原 Admin 页面

#### Scenario: Reject an external return path
- **WHEN** 认证请求携带外部 origin、协议相对路径或不允许的 `returnTo`
- **THEN** 系统丢弃该目标并使用安全的 locale-first入口

### Requirement: Canonical metadata and cache paths

Admin 页面 MUST 使用新的 locale-first canonical URL、当前 locale 的 metadata 和 noindex。旧路径重定向后不得继续作为页面 canonical 或独立缓存入口。

#### Scenario: Render canonical admin metadata
- **WHEN** 页面渲染 `/en-US/admin/users`
- **THEN** metadata 使用 `/en-US/admin/users` 作为 canonical，声明后台 noindex，并使用英文页面语言

#### Scenario: Revalidate the canonical path
- **WHEN** 后台页面或权限相关数据触发页面刷新
- **THEN** 系统使用新的 locale-first 路径执行 revalidation，旧路径只作为重定向入口
