# Spec Delta

## Purpose

为 SaaSForge 建立 PostgreSQL canonical schema、pgx v5 事务和可恢复的模块持久化行为。

## ADDED Requirements

### Requirement: Canonical persistence

生产路径 SHALL 使用 `backend/db/schema`、`backend/db/query` 和 SaaSForge migration 作为数据库事实源，并通过 pgx v5 repository 读写主责表。旧表查询和 `database/sql` 事务 MUST 不得出现在生产路径。

#### Scenario: Fresh database migration

- **WHEN** 在空 PostgreSQL 数据库执行完整迁移
- **THEN** canonical 表、约束、索引和 River 表按 checksum 创建且 schema drift 检查通过

#### Scenario: Transaction rollback

- **WHEN** 一个跨模块语义用例在提交前返回错误
- **THEN** 同一数据库事务内的写入全部回滚，且不产生部分账本、订单或 outbox 记录

### Requirement: Idempotent accounting and delivery

credits、payment webhook、退款和 notification outbox SHALL 使用幂等键和 payload 校验。credits 预占 MUST 通过行锁和状态机保证余额不会被并发请求透支。

#### Scenario: Duplicate webhook

- **WHEN** 同一 webhook event 和 payload 重复提交
- **THEN** 系统返回原处理结果且只产生一笔状态变化和审计记录

#### Scenario: Concurrent reservation

- **WHEN** 多个事务同时预占同一账户的剩余额度
- **THEN** 只有满足余额约束的事务成功，其余事务返回稳定错误并保持账本可重算

### Requirement: Recoverable outbox

notification outbox SHALL 支持 claim lease、visibility timeout、有限重试、永久失败和投递回执。数据库重启或 worker 重启后未完成的事件 MUST 可以重新领取。

#### Scenario: Lease expires

- **WHEN** worker 在 lease 到期前停止
- **THEN** 另一 worker 能重新领取事件，且事件不会并发投递两次
