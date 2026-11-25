# Design

## Context

当前生产入口已经开始创建 `pgxpool.Pool`，但多数领域 store 仍使用 `database/sql`、`*sql.Tx` 和历史表。`platformruntime.NewModules` 仍然装配内存 identity、credits、subscription、notification、content 和 admin 服务。HTTP 路由在运行时内部创建模块，callback、OAuth 和 Admin CSRF 仍是占位行为，Worker 未注册实际业务 handler。canonical schema 已定义 users、sessions、workspace_members、credit_*、ai_*、notification_outbox、content_entries、storage_objects 和 audit_events 等表，但查询入口和表主责没有统一登记。

本变更遵循 PostgreSQL 单主库、pgx v5、模块内 `usecase` 和语义端口的约束。外部 I/O 在数据库事务外执行，数据库状态变化通过同一事务提交。跨域用例归属发起业务模块，不新增全局 `backend/internal/application`。

## Goals / Non-Goals

**Goals:**

- 建立可检查的 canonical schema、迁移、查询和写入责任矩阵。
- 让生产路径只使用 pgx v5 和生成查询，并保证回滚、锁序、幂等和恢复行为。
- 让每个领域维护自己的规则、表和语义端口，跨域调用经过受控接口。
- 让 User API、Admin API、callback 和 Worker 从已装配组合根获得依赖。
- 用真实隔离 PostgreSQL 和 stub 外部依赖验证持久化、边界、生命周期和端到端流程。

**Non-Goals:**

- 不提供 MySQL 兼容或第二套运行时数据库实现。
- 不重写 V1.1 历史证据，不归档现有变更，不修改与本次收敛无关的前端页面。
- 不在本变更中新增业务产品能力或全局应用层。

## Decisions

### Canonical data ownership

| 模块 | 主责表 | 允许写入 | 跨域读取 |
| --- | --- | --- | --- |
| identity | `users`、`sessions`、`auth_tokens`、`oauth_identities`、`admin_users`、`admin_sessions`、`identity_audit` | identity repository | actor、session、admin authorization port |
| workspace | `workspaces`、`workspace_members`、`workspace_invitations` | workspace repository | identity actor port、受控成员查询 |
| subscription | `plans`、`subscriptions` | subscription repository | payment 状态端口、credits entitlement port |
| payment | `payment_orders`、`payment_webhook_events` | payment repository | subscription transition port、audit port |
| credits | `credit_accounts`、`credit_ledger`、`credit_reservations` | credits repository | subscription entitlement port、AI usage port |
| ai catalog/execution | `ai_providers`、`ai_capabilities`、`ai_models`、`ai_prices`、`ai_routes`、`ai_runs`、`ai_attempts` | AI repositories | credits、filevault、queue、notification semantic ports |
| notification | `notification_outbox` | notification outbox repository | mail delivery port、audit port |
| content | `content_entries` | content repository | locale/public read port |
| filevault | `storage_objects` | filevault repository | signed URL and receipt ports |
| admin/telemetry | `audit_events` | audit repository | identity authorization and module audit ports |

所有写入必须经过表主责模块。跨域 SQL 只能通过主责模块 query port 或登记的受控只读视图。`backend/db/query` 是查询源，`backend/internal/dbgen` 由 sqlc 生成且不能手工维护。

### Transaction and idempotency

模块 usecase 只接收语义事务端口，例如 `WithinTx(ctx, func(TxScope) error)`，不得暴露 `*pgx.Tx`。credits 预占、结算、释放和退款回收使用追加账本、行锁、状态机和带 payload 校验的幂等键。payment webhook、checkout、退款和 notification outbox claim 使用唯一幂等键。外部请求在事务外完成，结果回写使用原运行或事件身份。

### Domain boundaries

identity.Service 是身份主责，拆分 Auth、Registration、Profile、Admin 和 Notification port。workspace 维护成员、邀请、角色和权限策略。payment 从 subscription 分离，subscription 只维护计划和状态转换。AI execution usecase 通过 provider、credits、filevault、queue 和 notification 语义端口编排。ProviderAdapter 支持提交、查询、取消、回调验证、结果获取、用量归一化和错误分类。filevault 对外只暴露中立 Location、Receipt 和 WriteGuard port，云 SDK 留在 adapter。

### Composition and lifecycle

`bootstrap` 负责创建配置、数据库、迁移检查、repository、provider、R2、邮件和 River 依赖。`platformruntime` 只负责进程配置、健康探针、生命周期和已装配路由。User/Admin/callback handler 按 surface 分包，handler 只做协议转换、身份上下文、usecase 调用和错误映射。readiness 检查数据库、migration checksum、必要 repository 和外部依赖配置。Worker 使用 River 的真实 pgx client，job kind 和幂等键稳定，具体失败分类由对应 usecase 维护。

### Historical conversion

迁移前先生成只读快照和 checksum 证据。新增前向迁移将 `merchant_*`、`workspace_memberships`、旧 AI 和旧 filevault 数据转换到 canonical 表，重复执行必须安全且可审计。转换完成后生产查询删除旧表路径，不启用双写。旧表删除或重命名前必须有恢复快照和迁移重放验证。

## Risks / Trade-offs

- 一次性转换可能暴露历史数据缺失或重复，需要逐表计数、唯一键冲突报告和人工处置清单。
- pgx/sqlc 收敛会触及大量现有 store，阶段提交和聚焦测试用于限制回归范围。
- provider、R2 和邮件的外部失败仍可能发生在事务提交后，使用 outbox、reconciliation_required 和租约恢复保证最终一致性。
- 生产环境的 cookie Secure、OAuth redirect allowlist 和 Admin step-up 配置缺失时 readiness 必须失败，增加部署前配置要求。
