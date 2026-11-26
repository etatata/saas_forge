# Identity 与 workspace 边界证据

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 任务：3.1
- 相关提交：`df9de3c`、`c0b7f99`、`1d62a7e`
- 记录时间：2026-11-27，Asia/Shanghai

## 实现结果

- identity 暴露 Auth、Registration、Profile、Admin 和 Notification capability ports，并由 `identity.Service` 提供编译期实现断言。
- User API 使用窄 identity ports，workspace 通过 `workspaceBoundary` 接收 actor-bound capability，不导入 concrete identity service。
- 领域检查器登记了历史转换审计、站点设计配置、canonical provider adapter 和合法组合根依赖，避免合法 persistence boundary 被误报为跨域访问。

## 验证

```text
GOTMPDIR=/tmp/saasforge-go-tmp-31e GOCACHE=/tmp/saasforge-go-cache-31e \
go test ./internal/identity/... ./internal/workspace/... -count=1
PASS

GOCACHE=/tmp/saasforge-domain-cache-31 GOTMPDIR=/tmp/saasforge-domain-tmp-31 \
bash scripts/check-domain-imports.sh
PASS

GOTMPDIR=/tmp/saasforge-domain-tmp-31 GOCACHE=/tmp/saasforge-domain-cache-31 \
go test ./cmd/check-domain-imports ./cmd/check-domain-types -count=1
PASS
```

identity 与 workspace 测试由子 agent 在允许本地监听的环境执行，领域门禁修正后由当前工作区复验。
