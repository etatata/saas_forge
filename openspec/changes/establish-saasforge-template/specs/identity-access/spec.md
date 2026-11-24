# Spec Delta

## Purpose

为 SaaSForge 提供可复用的用户身份、空间成员和角色权限边界，使用户能够安全进入产品并在多租户环境中执行授权操作。

## ADDED Requirements

### Requirement: Email authentication

系统 SHALL 支持受 invitation 约束的邮箱注册、登录、邮箱验证、密码重置和会话撤销。验证 token 与重置 token MUST 单次消费并具有明确有效期。

#### Scenario: User registers with a valid invitation

- **WHEN** 用户提交与已投递、未使用且未过期的 bootstrap 或 workspace invitation 匹配的邮箱和符合策略的密码
- **THEN** 系统创建用户并建立对应默认空间或空间成员关系，邀请只接受一次

#### Scenario: Registration without a valid invitation

- **WHEN** 用户提交没有匹配有效 invitation 的邮箱注册请求
- **THEN** 系统拒绝创建用户、空间或成员关系，并返回可本地化的稳定错误码

#### Scenario: Expired reset token

- **WHEN** 用户使用已过期或已消费的密码重置 token
- **THEN** 系统拒绝重置并返回可本地化的稳定错误码

### Requirement: OAuth authentication

系统 SHALL 支持 Google 和 GitHub OAuth 登录与账号绑定。OAuth 流程 MUST 校验 state、PKCE、回调白名单和一次性授权码。

#### Scenario: OAuth creates user

- **WHEN** 未登录用户完成合法的 Google 或 GitHub OAuth 回调
- **THEN** 系统创建或找到对应用户并建立用户会话

#### Scenario: Invalid OAuth callback

- **WHEN** OAuth 回调的 state、PKCE 或回调地址校验失败
- **THEN** 系统拒绝登录并且不创建账号或会话

### Requirement: Magic link authentication

系统 SHALL 支持请求和消费魔法链接。系统 MUST 只保存 token 哈希，限制消费次数、有效期和适用账号。

#### Scenario: Magic link signs user in

- **WHEN** 用户使用有效且未消费的魔法链接
- **THEN** 系统建立用户会话并立即使该链接失效

#### Scenario: Magic link is reused

- **WHEN** 用户再次提交已经消费的魔法链接
- **THEN** 系统拒绝请求并保留已有会话状态

### Requirement: Workspace roles

系统 SHALL 支持用户角色、空间角色和平台后台角色。每个受保护请求 MUST 在服务端重新检查当前会话、空间成员身份和所需权限。

#### Scenario: Member reads workspace data

- **WHEN** 具有空间成员权限的用户请求当前空间资源
- **THEN** 系统只返回该空间内且符合角色权限的资源

#### Scenario: Cross-workspace access is rejected

- **WHEN** 用户使用其他空间的资源标识发起请求
- **THEN** 系统拒绝请求且不泄露资源是否存在

### Requirement: Session security

用户会话 MUST 使用安全 Cookie、CSRF 防护和可撤销的会话记录。高风险操作 MUST 要求 step-up 认证并记录审计事件。

#### Scenario: Revoked session is used

- **WHEN** 已撤销会话继续请求受保护 API
- **THEN** 系统拒绝请求并要求重新登录

#### Scenario: High-risk action requires step-up

- **WHEN** 用户执行绑定 OAuth、变更权限或修改支付设置等高风险操作
- **THEN** 系统要求 step-up 成功后才提交业务变更
