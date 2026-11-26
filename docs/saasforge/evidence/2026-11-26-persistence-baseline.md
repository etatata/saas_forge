# Canonical 持久化基线复核

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 任务：1.2
- 实施提交：`f5c3a26`
- 记录时间：2026-11-26，Asia/Shanghai

## 复核结果

- `backend/migrations-saasforge` 是运行时嵌入迁移入口，`backend/db/schema` 现在逐文件与其保持字节一致。
- `backend/sqlc.yaml` 固定使用 `db/schema`、`db/query`、`internal/dbgen` 和 pgx v5。
- `backend/internal/dbgen` 的 sqlc 生成文件继续以 `sqlc v1.27.0` 标记，聚焦编译测试通过。
- 生产组合根由 `bootstrap.Build` 装配 pgx identity、canonical repository 和 provider adapter。旧 merchant、workspace_memberships、旧 AI 和 filevault 查询没有被 User API、Admin API 或 Worker 的装配入口调用。

## 验证

```text
GOTMPDIR=/tmp/saasforge-go-tmp GOCACHE=/tmp/saasforge-go-cache go test ./migrations-saasforge ./internal/dbgen -count=1
PASS
git diff --check
PASS
```

兼容 store 中保留的历史 SQL 属于后续 2.1 和 3.1 的 repository 与身份边界收敛范围，本记录不覆盖其迁移完成状态。
