# Merchant Surface 最终门禁记录

> historical-only

## 范围

- OpenSpec 变更：`migrate-merchant-surface`
- 任务：5.2、5.3
- 复验时间：2026-11-29，Asia/Shanghai

## 通过项

- `go test ./internal/e2e -count=1` 通过。主链路覆盖身份注册与 OAuth、checkout/webhook 幂等、订阅对账、Credits 预占、provider stub、R2 stub、内容处置和 notification outbox。
- User API、Admin API、Worker、迁移、数据库、HTTP API、identity、filevault、notification、payment、platformruntime、queue、subscription 和 credits 聚焦 Go 测试通过。
- `go test ./internal/database -run TestLegacyConversionAuditMapsRowsAndReplays -count=1` 通过。
- `node --experimental-strip-types --test apps/web/test/*.test.ts` 通过，47/47。
- `node --test scripts/contracts.test.mjs` 通过，3/3。
- `node scripts/bundle-openapi.mjs --check` 通过。
- packages/api-client 与 apps/web TypeScript 检查通过。

## 阻断项

- `bash scripts/check.sh` 在 runtime persistence dependency 门禁处停止，当前生产依赖仍包含 `saasforge.local/backend/internal/workspace/store`。该收敛属于 `backend-architecture-convergence`，没有在本变更中扩大处理。
- `node --test scripts/browser/lifecycle.test.mjs` 的一个测试受执行环境限制，无法监听 `127.0.0.1`，返回 `listen EPERM`。其余 9/10 测试通过。
- Docker 隔离数据库封装因执行环境拒绝访问 Docker socket 未运行。对应 Go 集成测试已通过。

上述失败均已保留原始命令和环境原因，没有把未覆盖的门禁标记为通过。
