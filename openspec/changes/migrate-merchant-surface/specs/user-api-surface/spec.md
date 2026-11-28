# Spec Delta

## Purpose

为用户端提供稳定、可生成和可审计的 workspace、成员、邀请、计费、credits、AI、通知与 filevault API，使页面迁移依赖 canonical 业务契约。

## ADDED Requirements

### Requirement: Workspace API

User API SHALL 提供 workspace 列表、创建、读取、更新、成员和邀请操作，并在每次请求中校验用户会话与成员权限。

#### Scenario: List accessible workspaces

- **WHEN** 已认证用户请求 workspace 列表
- **THEN** API 只返回该用户可访问的 workspace 及其成员角色。

#### Scenario: Invite member with idempotency

- **WHEN** 有权限的成员使用幂等键发送邀请
- **THEN** API 创建或返回同一邀请结果，重复请求不会重复发送业务副作用。

### Requirement: Canonical user contracts

User API 的 OpenAPI 源契约 SHALL 作为 workspace、billing、credits、AI、notification 和 filevault 客户端的唯一来源。

#### Scenario: Generated client is fresh

- **WHEN** 源契约发生变化并运行契约生成检查
- **THEN** bundle、生成类型和 API client 与源契约一致。

#### Scenario: Unsupported legacy endpoint

- **WHEN** 用户端请求已下线的 creative、storyboard 或 marketing endpoint
- **THEN** API 返回受控的迁移错误，且不创建旧业务任务。

### Requirement: User API security

用户端写请求 SHALL 使用 User session、CSRF 校验和适用的幂等键，响应 SHALL 避免泄露其他 workspace 或后台数据。

#### Scenario: Missing CSRF token

- **WHEN** 用户端提交需要 CSRF 的写请求且缺少有效 token
- **THEN** API 拒绝请求并保持业务状态不变。

#### Scenario: Cross-workspace resource request

- **WHEN** 用户请求其他 workspace 的账单、通知、文件或 AI 运行
- **THEN** API 返回授权失败且不泄露资源详情。

### Requirement: Workspace console resources

User API SHALL expose workspace-scoped subscription, published catalog listing and AI run listing endpoints. Each endpoint SHALL authenticate the User session and verify workspace membership before reading data. Catalog responses SHALL include only active published views and AI run responses SHALL preserve queued, running, succeeded, failed and canceled states.

#### Scenario: Read console resources for an accessible workspace

- **WHEN** 已认证成员请求当前 workspace 的订阅、目录或 AI runs
- **THEN** API 返回对应 canonical 数据，并为列表响应提供 `nextCursor`。

#### Scenario: Console resource is unavailable

- **WHEN** 资源适配器未配置或底层服务暂不可用
- **THEN** API 返回带稳定错误码的 `503`，页面可以展示可重试状态。

#### Scenario: Console resource list is empty

- **WHEN** 当前 workspace 没有已发布目录项或 AI run
- **THEN** API 返回空 `items` 列表，页面展示空状态而不视为错误。
