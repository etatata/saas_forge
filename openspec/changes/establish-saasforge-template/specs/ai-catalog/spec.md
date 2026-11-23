# Spec Delta

## Purpose

为 SaaSForge 提供稳定的 AI 能力目录，让用户按能力和版本请求服务，让后台能够管理模型、供应商路由、可用范围和客户价格。

## ADDED Requirements

### Requirement: Capability catalog

系统 SHALL 发布文本、图片、音频和视频能力的可用目录。每个能力版本 MUST 描述输入输出约束、文件限制、语言、区域、同步或异步模式和启用状态。

#### Scenario: User lists capabilities

- **WHEN** 用户请求当前空间可用的 AI 能力
- **THEN** 系统只返回已发布且满足空间、区域、语言和权限条件的能力版本

#### Scenario: Disabled capability is requested

- **WHEN** 用户请求已停用的能力版本
- **THEN** 系统拒绝创建运行并返回稳定错误码

### Requirement: Provider routes

系统 SHALL 支持为能力版本配置供应商、模型和路由优先级。后台变更路由 MUST 记录操作者、发布时间和生效版本。

#### Scenario: Admin changes provider route

- **WHEN** 有权限的后台用户发布新的能力路由
- **THEN** 新创建的运行使用新路由，历史运行继续保留原路由快照

#### Scenario: Route has no available provider

- **WHEN** 已发布能力没有可用供应商路由
- **THEN** 系统将能力标记为不可用并拒绝新的运行

### Requirement: Capability pricing

系统 SHALL 为能力版本维护客户 credits 价格、供应商成本估算、币种和生效时间。价格版本一旦被运行引用 MUST 保持不可变。

#### Scenario: Price is published

- **WHEN** 后台发布新的能力价格版本
- **THEN** 新运行使用新价格，历史运行继续使用原价格快照

#### Scenario: Missing price

- **WHEN** 能力路由可用但没有当前有效价格
- **THEN** 系统拒绝运行创建并记录配置缺失原因

### Requirement: Input constraints

能力目录 SHALL 暴露结构化输入 schema 和参数白名单。用户提交未被 schema 允许的字段、尺寸、时长或文件类型时系统 MUST 拒绝请求。

#### Scenario: Valid capability input

- **WHEN** 用户提交符合能力版本 schema 的输入
- **THEN** 系统接受输入并进入额度预占流程

#### Scenario: Invalid provider parameter

- **WHEN** 用户提交未被能力版本允许的供应商参数
- **THEN** 系统拒绝请求且不把参数转发给供应商
