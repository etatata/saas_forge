# Spec Delta

## Purpose

为 SaaSForge 提供可追溯的订阅和一次性支付能力，使收入状态、权益周期、退款和外部支付事件保持一致。

## ADDED Requirements

### Requirement: Subscription plans

系统 SHALL 提供带周期、币种、试用规则和权益规则的订阅计划。已被订单或订阅周期引用的价格版本 MUST 保持不可变。

#### Scenario: User views active plans

- **WHEN** 用户请求当前 locale 和地区可用的计划
- **THEN** 系统返回已发布且适用的价格版本与权益说明

#### Scenario: Retired price is used

- **WHEN** 新结账请求引用已下线的价格版本
- **THEN** 系统拒绝创建结账并要求使用当前发布版本

### Requirement: Subscription lifecycle

系统 SHALL 支持订阅创建、试用、月付、年付、升级、降级、周期末取消和恢复。周期权益 MUST 按明确的生效时间发放。

#### Scenario: Subscription is canceled at period end

- **WHEN** 用户选择周期末取消
- **THEN** 当前周期保持可用，系统记录取消时间并阻止下一周期续费

#### Scenario: Subscription resumes before end

- **WHEN** 用户在取消生效前恢复订阅
- **THEN** 系统撤销周期末取消并保留原周期权益

### Requirement: One-time purchases

系统 SHALL 支持一次性商品和一次性权益。一次性订单 MUST 保存商品、价格、币种和权益快照。

#### Scenario: One-time payment succeeds

- **WHEN** 支付渠道确认一次性订单已到账
- **THEN** 系统将订单标记为已支付并发放对应一次性权益

#### Scenario: Payment amount mismatches

- **WHEN** 回调金额或币种与订单快照不一致
- **THEN** 系统拒绝入账并将事件标记为待人工核对

### Requirement: Payment provider integration

系统 SHALL 统一支付 provider 的 checkout、webhook 验签、订阅查询和退款结果。provider 返回的外部标识、金额、币种和状态 MUST 映射到本地订单或订阅。

#### Scenario: Unsupported provider operation

- **WHEN** 当前 provider 不支持请求的 checkout、订阅查询或退款操作
- **THEN** 系统拒绝操作并返回稳定的 provider capability 错误，不创建部分订单或权益

#### Scenario: Provider request fails

- **WHEN** provider 请求超时、返回不可重试错误或返回无法解析的状态
- **THEN** 系统保留本地待处理状态、记录可追踪错误并允许后续重试或人工处置

### Requirement: Checkout creation

系统 SHALL 为订阅和一次性商品创建绑定 workspace、价格版本、金额、币种和幂等键的 checkout。失效价格版本和不匹配的金额 MUST 被拒绝。

#### Scenario: Subscription checkout is created

- **WHEN** 用户使用已发布价格版本提交有效的订阅 checkout 请求
- **THEN** 系统创建本地待支付订单并返回可追踪的 provider checkout 结果

#### Scenario: One-time checkout is created

- **WHEN** 用户使用已发布的一次性商品价格版本提交有效 checkout 请求
- **THEN** 系统创建绑定商品、金额和币种快照的本地待支付订单，并返回可追踪的 provider checkout 结果

#### Scenario: Duplicate checkout request

- **WHEN** 相同 workspace、价格版本和幂等键的 checkout 请求重复提交
- **THEN** 系统返回原 checkout 结果且不创建第二笔本地订单或 provider checkout

### Requirement: Subscription reconciliation

系统 SHALL 支持从 provider 重新拉取订阅状态并按本地状态机更新。重新拉取 MUST 保存来源、拉取时间、远端状态和状态差异。

#### Scenario: Provider status has changed

- **WHEN** 后台用户或定时任务重新拉取订阅，且 provider 状态与本地状态不同
- **THEN** 系统只执行允许的状态转换并记录 reconciliation 结果和审计信息

#### Scenario: Local terminal fact is newer

- **WHEN** provider 返回的订阅状态早于本地已记录的退款、拒付或人工冻结事实
- **THEN** 系统保留本地较新的终态并记录需要人工核对的状态差异

### Requirement: Payment webhooks

系统 SHALL 验证支付 webhook 签名并按供应商事件 ID 去重。重复、乱序和晚到事件 MUST 遵循本地订单与订阅状态机。

#### Scenario: Duplicate webhook

- **WHEN** 已处理的供应商事件再次到达
- **THEN** 系统返回幂等成功并且不重复发放权益或 credits

#### Scenario: Late payment event

- **WHEN** 订单结束后收到合法但延迟的到账事件
- **THEN** 系统保存事件并按允许的状态转换处理，不覆盖更晚的退款或拒付事实

### Requirement: Refunds and invoices

系统 SHALL 支持后台发起退款、记录退款状态和提供发票摘要。退款 MUST 关联原订单、供应商退款 ID、操作者和审计记录。

#### Scenario: Refund is requested

- **WHEN** 具有权限的后台用户提交有效退款请求
- **THEN** 系统创建幂等退款操作并返回可追踪的退款状态

#### Scenario: Refund is repeated

- **WHEN** 同一订单的相同退款请求重复提交
- **THEN** 系统返回原退款结果并且不创建第二笔退款
