# Spec Delta

## Purpose

为 Google OAuth/OIDC 登录提供可由后台维护的 provider 配置，使授权入口、回调校验和身份交换能够在凭据轮换或配置发布后安全继续运行。

## ADDED Requirements

### Requirement: Google OAuth configuration

系统 SHALL 支持 Google provider 的启用状态、client ID、client secret reference、issuer、授权端点、token 端点、userinfo 端点、scope 和 redirect allowlist。未知 provider 或缺少必要字段 MUST 被拒绝。

#### Scenario: Valid Google configuration is saved

- **WHEN** 管理员提交完整的 Google OAuth/OIDC 配置和受保护的 client secret
- **THEN** 系统保存草稿并只返回 provider 状态、issuer 和脱敏凭据标识

#### Scenario: Redirect is outside allowlist

- **WHEN** OAuth 开始请求使用未发布配置允许的 redirect URI
- **THEN** 系统拒绝创建 OAuth state，不向 provider 发起授权流程

### Requirement: PKCE and provider identity validation

Google 登录 MUST 使用 state、PKCE、短期过期和一次性消费。回调 MUST 验证 provider、redirect URI、code verifier、issuer、provider subject 和已验证邮箱，客户端提供的身份字段不得覆盖 provider 返回值。

#### Scenario: OAuth callback has invalid state

- **WHEN** 回调使用未知、过期、已消费或与当前 provider 不匹配的 state
- **THEN** 系统拒绝创建会话并记录安全审计

#### Scenario: Provider identity is incomplete

- **WHEN** Google 返回缺少 subject、issuer 或已验证邮箱的身份
- **THEN** 系统拒绝绑定身份，不创建或更新本地账号

### Requirement: OAuth configuration reload

发布新的 Google OAuth 配置后，新的授权流程 MUST 使用新配置。已创建但尚未完成的 state MUST 按其绑定的配置版本继续校验或安全失效，已有用户会话 MUST 保持有效。

#### Scenario: Client secret is rotated

- **WHEN** 管理员发布新的 client secret
- **THEN** 新授权使用新 secret，旧 state 按绑定版本处理，不接受跨版本的 redirect 或 verifier

#### Scenario: OAuth provider is disabled

- **WHEN** 管理员发布 provider disabled 的版本
- **THEN** 新的 Google 登录入口返回稳定的 provider unavailable 错误，已有会话和本地身份记录保持可用

### Requirement: OAuth secret redaction

Google client secret、token exchange authorization header 和 provider 原始响应 MUST 不进入后台响应、日志或审计记录。配置测试结果只允许保存状态、耗时、provider request ID 和脱敏错误分类。

#### Scenario: OAuth configuration is tested

- **WHEN** 管理员执行 Google 配置测试
- **THEN** 系统返回连接和 discovery 结果摘要，不返回 client secret、authorization code 或 token
