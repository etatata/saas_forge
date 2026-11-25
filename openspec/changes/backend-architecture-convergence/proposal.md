# Proposal

## Why

SaaSForge 当前工作区同时存在内存服务、旧版 `database/sql` store、历史表查询和面向 PostgreSQL 的 pgx 运行时草稿。V1.1 变更中部分任务已经标记完成，但当前生产组合根尚未证明能够使用 SaaSForge canonical schema 完成持久化、回滚、恢复和跨模块原子操作。继续在此基线上叠加功能会扩大表主责、事务边界和运行时装配的不一致。

本变更用于追踪一次架构收敛，保留 V1.1 变更的历史证据，并以可重复的迁移、边界和运行时验证重新确认完成状态。

## What Changes

- 将 `backend/db/schema`、`backend/db/query` 和 `backend/migrations-saasforge` 收敛为 PostgreSQL 唯一数据库事实源，建立模块、表、迁移、查询和写入责任矩阵。
- 将持久化运行时统一为 pgx v5、`pgxpool.Pool`、`pgx.Tx` 和 sqlc 生成查询，替换生产路径中的旧表和 `database/sql` store。
- 以模块语义事务端口重构 identity、workspace、credits、subscription、payment、AI、notification、filevault、content 和 admin 的领域依赖。
- 增加 bootstrap 组合根，拆分 User API、Admin API、callback 和 Worker 的装配及生命周期，接入真实 River worker、OAuth、CSRF、step-up、readiness 和优雅关闭。
- 通过一次性前向迁移转换历史 `merchant_*`、`workspace_memberships`、旧 AI 和旧 filevault 数据，运行时不使用双写。
- 恢复领域 import/type 检查、迁移和契约新鲜度检查，并以隔离 PostgreSQL、provider stub、R2 stub 和 mail outbox 完成端到端验收。

## Capabilities

### New Capabilities

- `canonical-persistence`: SaaSForge canonical schema、pgx 事务、模块 repository、幂等账本、outbox 和迁移恢复行为。
- `domain-boundaries`: 领域主责、语义端口、跨域查询和 AI/provider/filevault 边界。
- `runtime-composition`: bootstrap、HTTP surface、OAuth/Admin 安全、readiness、生命周期和 River worker 装配。

### Modified Capabilities

无。V1.1 变更保留为历史规划，本变更通过新的 delta spec 记录重新确认的架构行为。

## Impact

- 代码影响 `backend/internal/**`、`backend/cmd/**`、`backend/db/**`、`backend/migrations-saasforge/**`、`backend/sqlc.yaml`、契约生成入口和检查脚本。
- 数据影响 canonical 表、迁移 checksum、历史表一次性转换和删除前快照。已应用迁移只能通过前向迁移修复。
- 运行依赖固定为 PostgreSQL、pgx v5、River、R2、邮件 provider stub 或实际配置。MySQL 兼容不在本变更范围内。
- 每个阶段独立提交并保留聚焦验证证据，最终在稳定基线执行完整门禁。
