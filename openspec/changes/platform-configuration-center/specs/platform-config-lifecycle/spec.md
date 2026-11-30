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

### Requirement: AI provider credential verification and publication

配置中心 SHALL 为 OpenRouter、Replicate 和 fal.ai 分别管理一个账号的连接，按供应商执行草稿验证、独立发布与回退。系统 MUST 将成功的鉴权证据绑定到被验证的草稿及凭据，且仅接受供应商要求鉴权的只读操作作为探测依据。

#### Scenario: First publication and independent rotation

- **WHEN** 管理员验证某家供应商的首个草稿并以预期版本 0 发布，之后替换其密钥
- **THEN** 首次发布成功，替换后的草稿需重新验证；其他两家的版本与凭据不受影响。留空沿用已有凭据，首次缺少凭据时拒绝验证和发布。

#### Scenario: Probe fails or credentials are revoked

- **WHEN** 认证被拒、探测超时、仅能访问匿名资源，或回退目标的历史凭据已撤销
- **THEN** 系统显示脱敏失败原因或未验证状态，阻止本次发布或回退，保留当前版本；验证期间不创建计费推理任务。

### Requirement: AI provider runtime adoption and task continuity

Worker 和回调进程 MUST 使用选定供应商的版本化连接。各进程 SHALL 在无需重启的情况下刷新，并提供可与已发布版本核对的加载状态。

#### Scenario: A running worker receives a new revision

- **WHEN** 管理员发布新版本且 Worker 成功加载
- **THEN** 新提交使用该版本的凭据。刷新失败的进程报告版本落后或不可用；数据库已有发布记录时，重启不切回环境凭据。

#### Scenario: A request is in flight during rotation

- **WHEN** 上游已接收请求，随后管理员轮换密钥，Worker 或回调进程重新启动
- **THEN** 系统使用任务记录的供应商、配置版本和上游标识继续处理原请求的查询或回调；历史凭据失效时报告可追踪的失败且不重复提交。

### Requirement: AI provider overview and access

供应商总览 SHALL 展示各家实际配置来源、验证状态、已发布版本和相关进程加载状态。配置读取和变更 MUST 沿用配置中心已有权限边界。

#### Scenario: Admin navigates from the provider overview

- **WHEN** 有目录查看权限的管理员在中文或英文后台打开供应商总览
- **THEN** 页面独立加载供应商摘要，无需读取档位列表。具备配置读取权限者可进入已选中该供应商的配置中心并返回同语言总览；仅有目录权限者看不到受保护的配置详情。

#### Scenario: Admin switches providers with a draft open

- **WHEN** 管理员在配置中心通过下拉框切换供应商
- **THEN** 表单、草稿、探测结果和版本历史对应选中的供应商，前一家的密钥输入不会带入新表单。只读管理员可查看授权的脱敏状态，无法探测、发布或回退。
