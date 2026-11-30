# Spec Delta

## Purpose

为用户端提供稳定的默认空间解析和切换能力，使登录、常规菜单与无空间入口能够复用同一个用户级空间偏好，同时保持成员权限、回退和初始化行为的一致性。

## ADDED Requirements

### Requirement: Resolve the default workspace

User API SHALL resolve one accessible default workspace for the authenticated user and SHALL preserve the existing fallback and initialization semantics.

#### Scenario: Saved default workspace is accessible

- **WHEN** 已认证用户的默认空间指针指向其仍可访问的空间
- **THEN** API 返回该空间及其当前成员角色，不列出其他空间供用户选择

#### Scenario: Saved default workspace is unavailable

- **WHEN** 默认空间指针为空、空间不存在或用户已失去成员关系
- **THEN** API 选择最早创建的可访问空间，更新默认空间指针并返回该空间

#### Scenario: User has no workspace

- **WHEN** 已认证用户没有任何可访问空间
- **THEN** API 在同一业务操作中创建个人空间、建立所有者关系、设置默认空间并返回该空间

#### Scenario: Concurrent default resolution

- **WHEN** 同一用户并发发起多个默认空间解析请求
- **THEN** API 最多保留一个有效初始化结果，所有成功请求返回同一默认空间

### Requirement: Update the default workspace

User API SHALL allow an authenticated user to set an accessible workspace as the default workspace through a CSRF-protected write operation.

#### Scenario: Set an accessible workspace as default

- **WHEN** 用户在空间设置中选择其仍属于成员的目标空间并提交有效写请求
- **THEN** API 持久化目标空间为默认空间，返回目标空间，并使后续默认解析返回该空间

#### Scenario: Set an inaccessible workspace as default

- **WHEN** 用户提交不属于其成员关系的空间标识
- **THEN** API 拒绝请求且默认空间指针保持不变，不泄露目标空间详情

#### Scenario: Missing CSRF protection

- **WHEN** 更新默认空间的写请求缺少有效 User session 或 CSRF 校验
- **THEN** API 拒绝请求且不改变默认空间偏好

### Requirement: Keep default workspace authorization current

Default workspace resolution and updates MUST validate the current user session and workspace membership on every request.

#### Scenario: Session is revoked

- **WHEN** 已撤销的用户会话请求解析或更新默认空间
- **THEN** API 拒绝请求并返回认证失败

#### Scenario: Membership is removed after selection

- **WHEN** 用户失去默认空间成员关系后再次解析默认空间
- **THEN** API 回退到仍可访问的空间或创建个人空间，并更新默认空间指针
