# Spec Delta

## Purpose

为 SaaSForge 提供独立的后台运营边界，使平台管理员能够配置商业、AI、邮件和内容能力，并对高风险操作保留完整审计。

## ADDED Requirements

### Requirement: Admin session

Admin API SHALL 使用独立会话受众、权限和 CSRF 策略。后台会话 MUST 支持撤销、高风险 step-up 和登录审计。高风险重新验证 MUST 仅使用 6 位 MFA 验证码，博客和产品文档直接发布不属于高风险重新验证范围。

#### Scenario: Admin signs in

- **WHEN** 管理员使用有效凭据和 MFA 完成登录
- **THEN** 系统建立后台会话并返回可发现的后台入口

#### Scenario: User session accesses admin API

- **WHEN** 普通用户会话请求后台 API
- **THEN** 系统拒绝请求且不泄露后台资源

#### Scenario: Direct content publish uses the regular admin session

- **WHEN** 持有 `content.publish` 的管理员使用通过来源和 CSRF 校验的有效后台会话直接发布博客或产品文档
- **THEN** 系统完成发布并记录审计，不要求新鲜的高危操作验证

### Requirement: Operational configuration

后台 SHALL 管理订阅计划、支付渠道、AI 供应商、能力、路由、价格、邮件模板和 CMS 内容。带版本的运营配置发布时 MUST 记录版本、生效时间和操作者。博客和产品文档的创建、审核、发布与转草稿规则见 [内容规范](../content-seo/spec.md)。

#### Scenario: Admin publishes AI price

- **WHEN** 有权限的管理员发布新的 AI 价格版本
- **THEN** 系统保存版本并让新运行使用该版本

#### Scenario: Invalid configuration is published

- **WHEN** 管理员发布缺少供应商、币种或能力约束的配置
- **THEN** 系统拒绝发布并指出缺失字段

### Requirement: Credit and payment operations

后台 SHALL 支持查询支付订单、退款状态、credits 账本和人工调整。人工调整和退款 MUST 使用幂等键、原因和审计记录。

#### Scenario: Admin adjusts credits

- **WHEN** 管理员提交带原因的额度调整
- **THEN** 系统追加调整账本并返回调整回执

#### Scenario: Adjustment is repeated

- **WHEN** 同一幂等键的额度调整再次提交
- **THEN** 系统返回原回执且不追加第二笔账本

### Requirement: Audit and redaction

高风险后台动作 SHALL 保存操作者、目标资源、动作、规则版本、幂等键和结果摘要。审计记录 MUST 脱敏密钥、Cookie、完整支付凭证和供应商原始正文。

#### Scenario: Sensitive action is audited

- **WHEN** 管理员变更供应商配置或发布内容
- **THEN** 系统保存可查询审计事件并隐藏敏感字段

#### Scenario: Audit is queried by unauthorized admin

- **WHEN** 没有审计读取权限的后台用户请求审计数据
- **THEN** 系统拒绝请求并保持审计记录不可见
