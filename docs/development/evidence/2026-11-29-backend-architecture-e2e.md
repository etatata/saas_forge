# backend-architecture-convergence E2E 验收记录

## 基线

- 变更：`backend-architecture-convergence`
- 日期：2026-11-29
- 执行方式：受控临时 PostgreSQL、provider stub、R2 stub 和 mail outbox

## 结果

- `TEST_DATABASE_PACKAGE=./internal/e2e TEST_DATABASE_FIXTURE_MODE=clone TEST_DATABASE_TMPFS=false TEST_DATABASE_TIMEOUT_MINUTES=10 bash scripts/test-database.sh -run '^TestSaaSForgeCurrentMainline$'` 通过。
- `TestSaaSForgeCurrentMainline` 覆盖邀请注册、OAuth、checkout、webhook、订阅重拉、credits 预占、AI 回调与轮询、文件上传、内容发布、邮件 outbox 和后台处置。
- `E2E_TEST_ARTIFACT_DIR=/tmp/saasforge-backend-e2e-20261129 node scripts/browser/run.mjs` 通过。
- `GOCACHE=/tmp/saasforge-final-audit-cache go test ./...` 通过。
- `GOCACHE=/tmp/saasforge-final-audit-cache go vet ./...` 通过。
- `bash scripts/check-saasforge.sh` 通过。
- `openspec validate --all --strict` 通过，5 个变更全部通过严格校验。

## 完整门禁限制

- `pnpm check` 未能启动工程门禁，pnpm 10.33.0 无法验证 npm registry signature。等价脚本入口已通过。
- 无 `TEST_DATABASE_URL` 时直接运行 `go test ./internal/e2e -run '^TestSaaSForgeCurrentMainline$' -count=1 -v` 按约定跳过。受控临时数据库运行结果作为本次验收依据。

验收期间未修改工作区中的其他未关联改动，也未输出凭证或测试数据库敏感信息。
