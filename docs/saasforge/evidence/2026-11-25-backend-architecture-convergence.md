# 后端架构收敛实施证据

## 基线

- OpenSpec 变更：`backend-architecture-convergence`
- 实施提交：`3fce21d`、`deb3703`、`7511645`、`e06b975`、`2b60e88`、`83bd9c5`、`6a44205`、`bbd4d1a`、`9ea4787`、`f4f9bc0`、`a8567de`、`44a7c9b`、`b8239e2`
- 记录时间：2026-11-25，Asia/Shanghai
- 数据库方案：PostgreSQL、pgx v5、SaaSForge migrations

## 已通过

- `openspec validate backend-architecture-convergence --strict`
- `GOCACHE=/tmp/saasforge-boundary-final3 bash scripts/check-domain-imports.sh`
- `GOCACHE=/tmp/saasforge-types-final3 bash scripts/check-domain-types.sh`
- `bash scripts/test-domain-imports.sh`，包含 admin monitoring 只读端口和反向依赖用例
- `bash scripts/test-database.sh`，隔离 PostgreSQL 迁移、重放、drift、回滚、并发迁移和 pgx 事务测试通过
- `bash scripts/smoke-processes.sh`，User API、Admin API 和 Worker 缺少数据库配置时均快速失败
- `GOCACHE=/tmp/saasforge-vet3 go vet ./internal/...`
- 聚焦 `go test` 覆盖 provider、bootstrap、credits、database、HTTP API、identity infra、notification 和 payment
- credits reservation SQL 测试覆盖行锁、追加账本、结算退款和释放回收
- credits 预占在并发幂等键冲突时会重新读取并锁定现有 reservation，payload 不一致会拒绝
- notification store 测试覆盖 claim lease、PostgreSQL 秒数 interval、投递回执和过期重排队
- notification 显式消息 ID 的 payload 冲突会返回幂等冲突错误
- payment store 测试覆盖订单幂等、webhook 幂等记录和处理标记
- OAuth 测试覆盖 provider subject、state、PKCE 参数和 redirect allowlist
- Admin HTTP 测试覆盖签名会话、双提交 CSRF 和审计 actor
- Admin provider activation 已通过 `ai_providers` 主责 repository 写入，并保留审计记录
- payment durable service 已通过语义 repository 接入 checkout、webhook、完成和退款
- `admin_operations` 已加入 canonical migration，使用唯一幂等键记录后台操作
- provider 测试覆盖 OpenRouter、Replicate、fal.ai、Bailian 的稳定 key 和 HTTP 生命周期入口

## 环境限制与未完成项

- 完整 `go test ./internal/...` 被当前 sandbox 的本地监听限制阻断。`platformruntime/server_test.go` 的 `127.0.0.1:0` 和 identity 的 `httptest.NewServer` 均收到 `bind: operation not permitted`。
- `pnpm contracts:generate` 和 `pnpm check` 未完成。Corepack 解析 `pnpm@10.33.0` 时无法通过 registry 签名校验，且当前网络不可达。
- sqlc 可执行文件及可下载的 sqlc module 不可用，生成查询新鲜度尚未重新生成验证。
- 历史 `merchant_*`、旧 AI 和旧 filevault 的完整快照、转换计数和隔离 PostgreSQL E2E 尚未完成。当前 0010 迁移只覆盖已确认的用户和 workspace membership 转换。
- River AI、payment、subscription 和 R2 handler 仍需要接入实际业务 usecase。当前 runtime 对未配置外部能力返回明确的 `ErrHandlerUnavailable`。

失败项保留在本记录中，后续通过结果需追加新的证据记录。
