# Spec Delta

## Purpose

为身份邮件和通知 outbox 提供可配置的 Resend 与 STARTTLS SMTP 投递后端，使管理员能够安全更新发件配置、验证投递能力，并让后续邮件使用已发布版本。

## ADDED Requirements

### Requirement: Resend and SMTP configuration

系统 SHALL 支持 Resend 和 STARTTLS SMTP 两种邮件 provider。配置 MUST 校验 provider、发件人、回复地址、SMTP host/port/TLS 或 Resend endpoint 与受保护凭据的完整性。

#### Scenario: Valid Resend configuration is saved

- **WHEN** 管理员提交 Resend API key、有效发件人和 provider 配置
- **THEN** 系统保存草稿并显示脱敏后的 provider 和发件人信息

#### Scenario: SMTP TLS configuration is invalid

- **WHEN** 管理员提交缺少 host/port、发件人或 STARTTLS 能力的 SMTP 配置
- **THEN** 系统拒绝保存并返回稳定的配置错误

### Requirement: Mail provider probe and test delivery

邮件配置发布前 MUST 验证 endpoint 或 SMTP 握手、TLS 证书、认证和发件人约束。管理员发起测试发送时 MUST 明确指定收件地址并记录结果，测试失败不得发布配置。

#### Scenario: Mail probe succeeds

- **WHEN** Resend 或 SMTP 完成连接、认证和发件人验证
- **THEN** 系统允许发布配置并记录探测结果摘要

#### Scenario: Test delivery fails

- **WHEN** provider 返回认证、TLS 或投递错误
- **THEN** 系统返回脱敏错误，不发布新版本且不泄露 provider 响应正文

### Requirement: Outbox uses published sender

邮件 outbox MUST 在发送任务执行时读取已发布的 sender snapshot。已进入 outbox 的消息 MUST 保留原消息内容和幂等标识，provider 切换不得重复创建消息。

#### Scenario: Mail provider is switched

- **WHEN** 管理员发布从 SMTP 到 Resend 的新版本
- **THEN** 后续投递任务使用 Resend，已有消息仍按原 outbox 状态继续处理

#### Scenario: Provider is unavailable during delivery

- **WHEN** 当前 sender 返回临时错误
- **THEN** Worker 按已有有限重试和失败分类处理，不把凭据写入日志或消息回执

### Requirement: Mail secret redaction

SMTP password、Resend API key 和其他邮件凭据 MUST 只写入或以脱敏标识返回。审计、日志、错误和测试结果 MUST 不包含明文凭据或完整授权 header。

#### Scenario: Mail configuration is queried

- **WHEN** 管理员读取邮件配置和历史版本
- **THEN** 响应和历史记录只显示 provider、发件人、状态和脱敏凭据标识
