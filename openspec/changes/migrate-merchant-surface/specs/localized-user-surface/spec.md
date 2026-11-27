# Spec Delta

## Purpose

为 SaaSForge 提供统一的 locale 用户端入口，使身份、空间、团队、订阅、通知和 AI 控制台从同一套用户会话与权限边界进入。

## ADDED Requirements

### Requirement: Locale user routes

用户端 SHALL 使用 `/{locale}/...` 路由承载认证、邀请和控制台页面。

#### Scenario: Supported locale opens login

- **WHEN** 用户访问 `/zh-CN/login` 或 `/en-US/login`
- **THEN** 系统展示对应语言的真实登录流程，并使用 User API 会话。

#### Scenario: Unsupported locale is handled

- **WHEN** 用户访问未支持的 locale 用户端路径
- **THEN** 系统使用默认 locale 回退或返回明确的路由错误，不进入后台页面。

### Requirement: Workspace-scoped console

控制台 SHALL 通过当前用户会话和 workspace 成员关系保护空间级页面。

#### Scenario: Member opens workspace settings

- **WHEN** 已登录成员访问 `/{locale}/app/workspaces/{wid}/settings`
- **THEN** 系统返回该 workspace 的设置页面，并按成员角色控制可执行操作。

#### Scenario: Cross-workspace access is rejected

- **WHEN** 用户访问不属于其成员关系的 workspace 页面
- **THEN** 系统拒绝访问且不返回目标 workspace 的数据。

### Requirement: User session boundary

用户端 SHALL 使用独立的 User session boundary 和 `saasforge_session` Cookie，后台会话 SHALL 继续使用独立 audience。

#### Scenario: Revoked user session is checked

- **WHEN** 用户会话被撤销后重新聚焦或恢复页面
- **THEN** 系统重新校验会话并阻止受保护页面继续显示。

#### Scenario: User session cannot enter admin

- **WHEN** 用户端 Cookie 请求后台页面或 Admin API
- **THEN** 系统拒绝请求，不把用户会话升级为后台会话。
