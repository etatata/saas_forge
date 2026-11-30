# Spec Delta

## Purpose

为平台外部集成和运行参数提供统一、可审计、可回退的配置生命周期，使管理员能够安全维护配置，并让 User API、Admin API 和 Worker 使用同一份已发布配置事实。

## ADDED Requirements

### Requirement: Typed configuration namespaces

平台配置 MUST 按 namespace 提供独立的 schema、默认值、校验规则和脱敏规则。读取或保存未知字段、未知 namespace 或不符合 schema 的值 MUST 被拒绝。

#### Scenario: Unknown configuration field is submitted

- **WHEN** 管理员提交 namespace 未声明的字段
- **THEN** 系统拒绝保存草稿并返回字段校验错误，当前版本保持不变

#### Scenario: Startup-only setting is submitted

- **WHEN** 管理员尝试修改数据库连接、根加密密钥、会话签名密钥、服务地址或前端 Origin
- **THEN** 系统拒绝后台修改并指出该设置必须通过环境或 Secret Manager 提供

### Requirement: Draft and published versions

每个 namespace MUST 独立保存草稿、已发布版本、版本号、schema 版本、操作者、原因和生效时间。发布 MUST 使用 expected revision 和幂等键，并在同一事务中更新当前版本与审计事实。

#### Scenario: Published configuration is concurrent

- **WHEN** 管理员提交的 expected revision 早于当前版本
- **THEN** 系统返回冲突错误，不发布新版本且不改变当前配置

#### Scenario: Publish is repeated

- **WHEN** 同一 namespace 使用同一幂等键重复发布
- **THEN** 系统返回原发布结果且不创建第二个生效版本

### Requirement: Secret protection and redaction

凭据 MUST 使用 secret reference 或独立加密密文保存。后台读取、日志、错误响应和审计摘要 MUST 只返回脱敏值，修改凭据的请求 MUST 支持只写字段并允许保留已有凭据。

#### Scenario: Configuration is read

- **WHEN** 有权限的管理员读取包含凭据的 namespace
- **THEN** 响应只包含 provider、状态、更新时间和脱敏标识，不包含明文 secret

#### Scenario: Secret is changed

- **WHEN** 管理员提交新的 secret 字段并发布配置
- **THEN** 系统保存受保护的凭据，审计记录只保存字段变更摘要

### Requirement: Runtime snapshot refresh

> 后续适用范围：业务文件 storage 在整体切换期间及版本落后时，遵循[项目级运行时切换规范](../../../switch-project-file-storage/specs/storage-backends/spec.md#requirement-coordinated-runtime-activation)。

User API、Admin API 和 Worker MUST 在启动时加载已发布配置，并在发布后刷新对应 namespace 的运行时快照。刷新 MUST 原子替换，刷新失败时继续使用上一份有效快照并暴露 namespace 的落后或不可用状态。

#### Scenario: Configuration is published while services are running

- **WHEN** namespace 发布了新版本且服务进程仍在运行
- **THEN** 各进程在收到版本通知或检查到版本变化后使用新快照处理后续请求

#### Scenario: Runtime refresh fails

- **WHEN** 新配置无法构造可用适配器
- **THEN** 系统继续使用上一份有效快照，readiness、日志和指标标记新版本未生效

### Requirement: Admin authorization and audit

配置读取 MUST 需要 platform-config.read，配置保存、测试、发布和回退 MUST 需要 platform-config.configure、真实 CSRF、step-up 和幂等键。每次高风险操作 MUST 记录操作者、namespace、版本、原因和脱敏结果。

#### Scenario: Unauthorized configuration write

- **WHEN** 没有 platform-config.configure 的后台会话提交配置变更
- **THEN** 系统拒绝请求，不保存草稿、不调用外部探测且不泄露配置内容

#### Scenario: Sensitive operation is audited

- **WHEN** 管理员发布含凭据或外部集成的 namespace
- **THEN** 系统写入可查询审计事件和幂等操作记录，凭据值不进入审计数据
