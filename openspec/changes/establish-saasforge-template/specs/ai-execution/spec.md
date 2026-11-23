# Spec Delta

## Purpose

为 SaaSForge 提供可恢复的 AI 运行能力，统一 OpenRouter、Replicate 和 fal.ai 的同步、异步、队列与回调差异。

## ADDED Requirements

### Requirement: AI run lifecycle

系统 SHALL 为每次 AI 请求创建唯一运行标识，并提供 queued、running、succeeded、failed、canceled 和 reconciliation_required 状态。状态转换 MUST 可追溯且不可跳过终态。

#### Scenario: Run is created

- **WHEN** 用户提交有效能力输入且额度预占成功
- **THEN** 系统创建 queued 运行并返回运行标识

#### Scenario: Terminal run is updated

- **WHEN** 已完成运行收到再次成功或失败通知
- **THEN** 系统保持原终态并返回幂等结果

### Requirement: Provider adapter execution

系统 SHALL 通过统一适配器调用 OpenRouter、Replicate 和 fal.ai。供应商密钥、SDK 类型和供应商状态不得出现在用户端 API 响应。

#### Scenario: OpenRouter text request

- **WHEN** 文本能力路由到 OpenRouter 且调用成功
- **THEN** 系统保存模型、供应商、用量和结构化输出

#### Scenario: Replicate or fal async request

- **WHEN** 图片、音频或视频能力提交到 Replicate 或 fal.ai
- **THEN** 系统保存供应商请求标识并通过回调或轮询更新统一运行状态

### Requirement: Webhook and polling recovery

系统 SHALL 验证 AI 供应商回调并按供应商请求标识去重。回调丢失时 Worker MUST 能够通过轮询或主动查询恢复运行状态。

#### Scenario: Duplicate provider callback

- **WHEN** 同一供应商回调重复到达
- **THEN** 系统只处理一次输出和计量结算

#### Scenario: Callback is missing

- **WHEN** 异步供应商已接受请求但在规定时间内没有回调
- **THEN** 系统进入轮询或核对流程，不重复创建供应商请求

### Requirement: Retry classification

系统 SHALL 区分可重试错误、不可重试错误和结果未知错误。重试 MUST 复用原运行与 attempt 身份并受租约和次数限制。

#### Scenario: Provider rate limit

- **WHEN** 供应商返回可恢复限流错误
- **THEN** 系统按退避策略重新调度同一运行并保持原额度预占

#### Scenario: Unknown provider result

- **WHEN** 请求已发送但网络中断导致结果未知
- **THEN** 系统将运行标记为 reconciliation_required，禁止直接重试产生第二次供应商请求

### Requirement: Output isolation

图片、音频和视频输出 SHALL 保存到受空间授权保护的文件对象。用户只能通过授权检查后的短期访问地址读取输出。

#### Scenario: User reads own output

- **WHEN** 运行属于当前空间且输出已完成
- **THEN** 系统返回受时效限制的输出访问地址

#### Scenario: User reads another space output

- **WHEN** 用户请求其他空间的输出标识
- **THEN** 系统拒绝请求且不返回对象路径或存在性信息
