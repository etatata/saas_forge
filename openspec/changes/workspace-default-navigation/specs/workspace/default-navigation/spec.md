# Spec Delta

## Purpose

为用户端建立围绕默认空间的连续导航体验，使认证完成、控制台入口和工作区菜单直接进入用户常用空间，并把空间切换集中到空间设置页面。

## ADDED Requirements

### Requirement: Enter the default workspace after authentication

User authentication flows SHALL enter the resolved default workspace when no valid return destination is supplied.

#### Scenario: Password login completes

- **WHEN** 用户在用户端完成邮箱密码登录且没有有效的 `returnTo`
- **THEN** 系统直接进入该用户默认空间的 AI 目录页面

#### Scenario: OAuth login completes

- **WHEN** 用户完成合法的 OAuth 回调且没有有效的 `returnTo`
- **THEN** 系统直接进入该用户默认空间的 AI 目录页面

#### Scenario: Magic link login completes

- **WHEN** 用户消费合法的魔法链接且没有有效的 `returnTo`
- **THEN** 系统直接进入该用户默认空间的 AI 目录页面

#### Scenario: Protected deep link is preserved

- **WHEN** 用户通过受保护的空间页面进入登录流程并携带同 locale 下的有效 `returnTo`
- **THEN** 认证完成后返回原始目标并继续执行该页面的会话和成员校验

### Requirement: Canonicalize unscoped console routes

Authenticated user console routes without a workspace identifier SHALL resolve to the default workspace and SHALL preserve the requested console section.

#### Scenario: Console home opens

- **WHEN** 已认证用户访问 `/{locale}/app`
- **THEN** 系统进入默认空间的 AI 目录页面

#### Scenario: Section entry opens

- **WHEN** 已认证用户访问 `/app/ai`、`/app/ai/runs`、`/app/credits` 或 `/app/billing`
- **THEN** 系统进入默认空间对应的 workspace-scoped 页面

#### Scenario: Default resolution fails

- **WHEN** 无空间入口无法解析默认空间
- **THEN** 系统展示可重试的受控状态，不展示需要用户重复选择的完整空间卡片列表

### Requirement: Route workspace menus through the default workspace

Workspace-related user menus SHALL target the resolved default workspace, while the account and security entry SHALL remain user-scoped.

#### Scenario: User opens a workspace menu item

- **WHEN** 用户从控制台侧边栏选择控制台、AI、Credits、通知、订阅与账单中的任一项
- **THEN** 系统进入默认空间对应的页面

#### Scenario: User opens space settings

- **WHEN** 用户从其他用户端页面选择空间设置
- **THEN** 系统进入默认空间的空间设置页面，并在该页面提供空间列表与切换操作

#### Scenario: User selects another workspace in settings

- **WHEN** 用户在空间设置中选择可访问的其他空间
- **THEN** 系统持久化新的默认空间偏好并进入该空间的设置页面，后续工作区菜单使用新的默认空间

#### Scenario: User opens account security

- **WHEN** 用户从侧边栏选择账号与安全
- **THEN** 系统进入用户级账号页面，不要求先选择空间

### Requirement: Hide team navigation entry

The user interface SHALL hide the “团队与访问” navigation entry while preserving the existing route authorization and workspace membership checks.

#### Scenario: Sidebar renders workspace navigation

- **WHEN** 用户打开任一用户端空间页面或空间设置页面
- **THEN** 侧边栏和空间设置内部导航不显示“团队与访问”入口

#### Scenario: Team route is opened directly

- **WHEN** 具有相应权限的用户直接访问团队与访问路由
- **THEN** 系统继续按现有会话、成员关系和角色权限提供或拒绝页面

#### Scenario: Unauthorized team route is opened directly

- **WHEN** 用户直接访问不属于其成员关系或无权操作的团队路由
- **THEN** 系统拒绝访问且不泄露团队数据
