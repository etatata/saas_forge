# Spec Delta

## Purpose

为 SaaSForge 提供可审计的 credits 计量能力，使订阅权益、一次性购买、AI 运行和退款都能在同一账本中保持一致。

## ADDED Requirements

### Requirement: Credit account

每个可计量空间 SHALL 拥有 credits 账户。系统 MUST 区分可用、预占和已结算额度，并且所有余额变化都能追溯到一个账本事件。

#### Scenario: User reads credit balance

- **WHEN** 有权限的空间成员请求额度余额
- **THEN** 系统返回可用、预占、已结算和账本更新时间

#### Scenario: Unauthorized balance read

- **WHEN** 不属于目标空间的用户请求额度余额
- **THEN** 系统拒绝请求且不返回余额信息

### Requirement: Append-only ledger

系统 SHALL 以追加账本记录 subscription grant、one-time purchase、manual adjustment、reservation、settlement、release 和 refund reversal。已提交账本事件 MUST 不被更新或删除。

#### Scenario: Subscription grants credits

- **WHEN** 一个订阅周期确认到账并满足权益发放条件
- **THEN** 系统在同一业务结果中追加周期发放账本事件

#### Scenario: Ledger correction

- **WHEN** 后台需要纠正一笔错误额度
- **THEN** 系统追加带原因和操作者的反向或调整事件

### Requirement: Credit reservation

AI 运行 MUST 在执行前创建幂等额度预占。预占金额不足时系统 MUST 拒绝运行创建且不产生外部供应商调用。

#### Scenario: Reserve credits for AI run

- **WHEN** 用户提交预估额度在可用余额内的 AI 运行
- **THEN** 系统创建预占并返回运行标识

#### Scenario: Insufficient credits

- **WHEN** 用户提交预估额度超过可用余额的 AI 运行
- **THEN** 系统拒绝运行并保持账本和余额不变

### Requirement: Settlement and release

运行完成后系统 SHALL 按实际用量结算或释放预占。重复完成、重复失败和结果未知状态 MUST 使用同一运行幂等键处理。

#### Scenario: AI run succeeds

- **WHEN** AI 运行成功并得到可验证的实际用量
- **THEN** 系统结算实际 credits 并释放未使用的预占

#### Scenario: AI run fails

- **WHEN** AI 运行确认失败且没有可交付输出
- **THEN** 系统释放预占且不产生客户消费账本

### Requirement: Refund reversal

支付退款或订阅权益回收 SHALL 追加对应的 credits 反向事件。反向金额 MUST 受到已使用额度和退款政策约束。

#### Scenario: Refund reverses unused credits

- **WHEN** 已到账订单退款且对应 credits 尚未使用
- **THEN** 系统追加退款回收事件并减少可用余额

#### Scenario: Refund exceeds unused credits

- **WHEN** 退款涉及已被使用的 credits
- **THEN** 系统保留使用事实并按退款政策进入待人工处理状态
