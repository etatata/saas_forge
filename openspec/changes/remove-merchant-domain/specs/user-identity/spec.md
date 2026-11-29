# Spec Delta

## Purpose

统一 SaaSForge 的用户身份、会话、资料和历史数据入口，消除运行时 merchant 身份域。

## ADDED Requirements

### Requirement: User identity domain

系统 SHALL 使用 `user` 作为普通用户身份域，Admin 继续使用独立的 `admin` 身份域。

#### Scenario: User login

- **WHEN** 用户通过密码、魔法链接或 OAuth 登录
- **THEN** 系统创建 canonical `users` 和 `sessions` 关联的用户会话，并返回 `identityDomain: user`

#### Scenario: User session cannot enter admin

- **WHEN** user session 请求 Admin 页面或 Admin API
- **THEN** 系统拒绝请求，不授予 Admin 权限

### Requirement: Canonical user profile

用户资料、资料修订号和头像版本 SHALL 存储在 canonical user 表和 user avatar 表中。

#### Scenario: Profile migration

- **WHEN** legacy conversion 已完成且执行用户域迁移
- **THEN** 可映射资料、头像元数据、workspace 成员和审计关联进入 canonical 表

#### Scenario: Legacy session invalidation

- **WHEN** 用户域迁移完成
- **THEN** merchant session、challenge 和旧 CSRF 凭证全部失效，用户通过 user 入口重新登录

### Requirement: User contract names

公开用户契约 SHALL 使用 UserSession、User* 类型和 user operation ID，不发布 merchant 身份名称。

#### Scenario: Generated contract

- **WHEN** 运行契约 bundle 和 TypeScript client 生成
- **THEN** 生成物只包含 user 身份名称和 user Admin 路径

### Requirement: Configurable registration policy

系统 SHALL 支持 `open` 与 `invite` 两种注册策略，并为通用模板默认启用 `open`。注册策略、邮箱验证、幂等处理和 workspace 初始化 MUST 在 User API、客户端和 locale 页面保持一致。

#### Scenario: Open registration

- **WHEN** 系统处于 `open` 策略且用户提交有效邮箱和符合策略的密码，没有提供 invitation token
- **THEN** 系统创建待验证用户、发送一次性邮箱验证通知并返回可本地化的注册结果，不要求 invitation

#### Scenario: Registration requires verification

- **WHEN** 公开注册用户尚未完成邮箱验证并尝试创建用户会话
- **THEN** 系统拒绝登录并返回稳定的邮箱验证错误码，验证成功后允许登录并创建个人 workspace 与 owner member

#### Scenario: Invitation registration

- **WHEN** 系统处于 `invite` 策略且用户提交没有匹配有效 invitation 的注册请求
- **THEN** 系统拒绝创建用户、workspace 或 member，并返回可本地化的稳定错误码

#### Scenario: Registration replay

- **WHEN** 同一注册请求使用相同幂等键重复提交，或在写请求缺少来源与 CSRF 校验
- **THEN** 系统返回同一注册结果或安全错误，不重复创建用户、workspace、member 或邮箱验证通知
