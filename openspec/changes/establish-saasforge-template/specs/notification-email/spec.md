# Spec Delta

## Purpose

为 SaaSForge 提供可追踪的事务邮件和站内通知能力，使认证、支付、订阅、credits 和 AI 运行结果能够按用户语言可靠送达。

## ADDED Requirements

### Requirement: Localized templates

系统 SHALL 按模板键、locale 和版本管理欢迎、邮箱验证、魔法链接、密码重置、订阅、支付收据、退款、credits 和 AI 通知模板。

#### Scenario: Email uses user locale

- **WHEN** 用户触发已配置的事务邮件且语言为 `en-US`
- **THEN** 系统使用对应 locale 的已发布模板版本发送邮件

#### Scenario: Locale template is missing

- **WHEN** 目标 locale 没有已发布模板
- **THEN** 系统使用配置的默认语言模板并记录回退原因

### Requirement: Transactional outbox

业务事务 SHALL 通过 outbox 记录待发送邮件。outbox 记录 MUST 保存模板版本、收件人摘要、幂等键和关联业务对象。

#### Scenario: Payment receipt is queued

- **WHEN** 支付入账事务提交成功
- **THEN** 系统在同一事务中写入支付收据 outbox 记录

#### Scenario: Core transaction rolls back

- **WHEN** 支付入账事务回滚
- **THEN** 系统不发送对应收据邮件

### Requirement: Delivery retry

Worker SHALL 对临时投递失败执行有限重试，并记录供应商消息 ID、投递状态、重试次数和最终失败原因。

#### Scenario: Temporary email failure

- **WHEN** 邮件供应商返回临时失败
- **THEN** 系统保留 outbox 记录并按退避策略重试

#### Scenario: Permanent email failure

- **WHEN** 邮件供应商返回不可重试失败
- **THEN** 系统将投递标记为最终失败并生成可查询的运营事件

### Requirement: In-app notifications

系统 SHALL 为订阅、支付、退款、credits 和 AI 运行提供站内通知，用户可以查看、标记已读和按离页时间恢复未读状态。

#### Scenario: User reads notifications

- **WHEN** 用户打开通知中心
- **THEN** 系统按当前空间和用户权限返回未读与历史通知

#### Scenario: Notification scope is invalid

- **WHEN** 用户请求其他空间的通知
- **THEN** 系统拒绝请求且不泄露通知内容
