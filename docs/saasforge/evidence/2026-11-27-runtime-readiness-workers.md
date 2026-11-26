# Runtime readiness 与 River worker 证据

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 任务：4.3
- 实施提交：`2450960`
- 记录时间：2026-11-27，Asia/Shanghai

## 实现结果

- `Runtime.Ready` 检查数据库连接、外部配置、必要 repository、migration checksum 和 canonical 表。
- `RunWorker` 通过真实 River pgx client 注册 AI、email、payment、subscription 和 R2 五类 handler。
- AI handler 从 canonical `ai_runs` 读取 provider/input，调用 ProviderAdapter 并幂等写回状态与结果。
- R2 handler 执行 provider probe、对象读取和 receipt SHA-256/size 校验。

## 验证

```text
GOCACHE=/tmp/saasforge-go-cache-43e GOTMPDIR=/tmp/saasforge-go-tmp-43e \
go test ./internal/platformruntime ./internal/bootstrap ./internal/queue \
  ./internal/ai/execution/... ./internal/ai/provider ./internal/filevault/storage -count=1
PASS

bash scripts/check-runtime-persistence-deps.sh
PASS
bash scripts/check-domain-imports.sh
PASS
bash scripts/check-domain-types.sh
PASS
```

聚焦测试由子 agent 在允许本地监听的环境执行，受限环境中的临时监听失败已完成提升复验。
