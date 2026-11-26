# Traceability

## 来源到任务

| 用户方案要求 | OpenSpec 任务 | 主要实现入口 | 验证证据 |
| --- | --- | --- | --- |
| 新建架构收敛变更和责任矩阵 | 1.1、6.1 | `proposal.md`、`design.md`、`tasks.md`、检查器登记 | OpenSpec validate、矩阵检查记录 |
| canonical schema、pgx v5、sqlc 和历史转换 | 1.2、1.3、2.1 | `backend/db/schema`、`backend/db/query`、`backend/migrations-saasforge`、`backend/sqlc.yaml` | 空库迁移、重放、schema drift、生成新鲜度 |
| 事务端口、credits、payment、notification 持久化 | 2.2–2.5 | 对应模块 `usecase`、`store`、`repository` 和事务 port | 回滚、并发预占、重复 webhook、outbox lease、重启恢复 |
| identity、workspace、subscription/payment、AI、filevault 边界 | 3.1–3.5 | `backend/internal/{identity,workspace,subscription,payment,ai,filevault,notification}` | import/type checker、跨域 SQL、状态机测试 |
| bootstrap、HTTP、OAuth、Admin、readiness、Worker | 4.1–4.5 | `backend/internal/bootstrap`、`backend/internal/platformruntime`、`backend/internal/httpapi`、`backend/cmd` | runtime、callback、security、worker 测试和 smoke |
| 契约、E2E 和最终门禁 | 5.1–5.5 | `contracts/openapi`、`packages/api-client`、`test/integration`、`scripts` | OpenAPI 生成、隔离 PostgreSQL E2E、`pnpm check` |
| 文档、历史状态和验证证据 | 6.1–6.3 | `docs/development`、`docs/development/evidence`、本变更产物 | 证据索引、V1.1 完成项复核、最终稳定基线门禁 |

## 验证记录

| 阶段 | 基线 | 命令或场景 | 结果 | 记录位置 |
| --- | --- | --- | --- | --- |
| 1 | `f4f9bc0` | 表主责、迁移清单和 schema 入口已登记。完整空库迁移与历史转换证据待补 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |
| 2 | `f4f9bc0` | pgx repository、credits、payment 和 notification 聚焦测试 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |
| 3 | `f4f9bc0` | provider、AI execution、filevault port 和 domain import/type 检查 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |
| 4 | `f4f9bc0` | bootstrap、HTTP、OAuth、Admin、readiness 和 River 注册聚焦测试 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |
| 5 | `58a9341` | OpenAPI、完整内部 Go、迁移、边界和 `pnpm check` 已通过。浏览器主链路 fixture 仍被历史 `accesspolicy` 依赖阻断 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |
| 6 | `f3d104e` | 运维指南、traceability、失败和成功证据已更新。最终稳定基线仍等待 E2E blocker 关闭 | 部分通过 | `docs/saasforge/evidence/2026-11-25-backend-architecture-convergence.md` |

## 证据规则

- 每个阶段完成后保留命令、基线、环境、起止时间、退出状态和失败项。
- 失败记录追加保存，不覆盖既有证据。后续通过结果必须引用实际覆盖的源码、配置和场景。
- 任务只有在实现、指定条件验证和阶段 Git commit 都完成后才可从 `- [ ]` 更新为 `- [x]`。
