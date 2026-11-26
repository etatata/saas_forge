# 持久化 repository 收敛证据

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 任务：2.1
- 相关提交：`0f0d974`、`e1899e3`、`66027e4`
- 记录时间：2026-11-27，Asia/Shanghai

## 实现结果

- canonical provider 配置 repository 位于 `backend/internal/ai/catalog/store`，bootstrap 不再导入旧 `ai/store`。
- 生产组合根使用 pgx pool 和 canonical credits、payment、subscription、content、notification、admin、identity repository。
- 旧 identity、workspace 和 AI store 仅保留在显式 legacy 兼容路径，默认 User API、Admin API 和 Worker 依赖闭包不再包含这些包。
- `backend/sqlc.yaml`、canonical schema 镜像和 `internal/dbgen` 生成包已通过基线新鲜度检查。

## 验证

```text
bash scripts/check-runtime-persistence-deps.sh
PASS

GOCACHE=/tmp/saasforge-go-cache-21 GOTMPDIR=/tmp/saasforge-go-tmp-21 \
go test ./internal/ai/catalog/store ./internal/credits/... ./internal/payment/... \
  ./internal/subscription/... ./internal/content/... ./internal/admin/... \
  ./internal/notification/... ./internal/bootstrap ./internal/identity/infra -count=1
PASS

go list -deps ./cmd/user-api ./cmd/admin-api ./cmd/saasforge-worker
PASS
```

以上验证由子 agent 在当前共享工作区执行，未修改文件。
