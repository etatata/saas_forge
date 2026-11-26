# 历史表转换审计证据

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 迁移：`backend/migrations-saasforge/0014_legacy_conversion_audit.sql`
- schema 镜像：`backend/db/schema/0014_legacy_conversion_audit.sql`
- 验证测试：`backend/internal/database/legacy_conversion_test.go`

## 转换行为

0014 在 0010、0013 的快照基础上创建 `legacy_conversion_runs` 和 `legacy_conversion_issues`。每个历史源表记录源行数、SHA-256 checksum、已转换行数、未解析行数和状态。转换只使用前向写入和幂等键，不启用运行时双写。

已覆盖的来源与 canonical 目标如下。

| 历史来源 | canonical 目标 | 未解析处理 |
| --- | --- | --- |
| `merchant_users` | `users` | 无效 UUID、空邮箱和邮箱冲突进入 issue |
| `workspace_memberships` | `workspace_members` | 缺少用户或 workspace 进入 issue |
| `file_replicas` | `storage_objects` | 缺少 object key 进入 issue |
| `system_asset_files` | `storage_objects` | 缺少 object key 进入 issue |
| `generation_reserves` | `credit_reservations` | 无效 workspace、金额或幂等键进入 issue |
| `ai_calls` | `ai_runs` | 缺少 canonical workspace 或 capability 进入 issue |
| `ai_generations` | `ai_attempts` | 缺少 canonical run 进入 issue |
| `files`、`file_versions`、`upload_sessions` | 暂无一对一 canonical 表 | 保留 `manual_mapping_required` issue，状态为 `partial` |

`legacy_conversion_issues.payload` 保存原始 JSON 行和稳定摘要。转换失败的行不会被静默丢弃，也不会阻止其他合法行完成转换。

## 验证结果

在隔离 PostgreSQL 中先应用 0001-0009，再创建历史来源表和代表性数据，最后按真实顺序应用 0010-0014。测试确认所有可映射来源的计数和状态、三个暂未映射来源的 issue 计数，以及删除 0014 migration tracking 后重新执行的幂等结果。

```text
TEST_DATABASE_PACKAGE=./internal/database TEST_DATABASE_FIXTURE_MODE=clone bash scripts/test-database.sh -run TestLegacyConversionAuditMapsRowsAndReplays -count=1
PASS: TestLegacyConversionAuditMapsRowsAndReplays
```

干净 SaaSForge 数据库的完整 migration baseline 和 migration replay 也通过，历史来源表不存在时会登记为 `absent`，不会创建双写路径。

## 生产入口审计

当前生产代码仍有旧表查询入口，主要位于 `backend/internal/identity/store`、`backend/internal/workspace/store` 和 `backend/internal/filevault/store`。这些入口必须在后续 repository 收敛阶段迁移到 canonical 表后，才能完成 OpenSpec 任务 1.2。0014 不修改这些运行时查询，也不将 `files`、`file_versions`、`upload_sessions` 等表误标记为已转换。
