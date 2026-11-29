# establish-saasforge-template 验收记录

## 基线

- 变更：`establish-saasforge-template`
- 日期：2026-11-29
- 执行方式：受控临时 PostgreSQL、provider stub、R2 stub、mail outbox 和 Playwright runner

## 结果

- `TEST_DATABASE_PACKAGE=./internal/e2e TEST_DATABASE_FIXTURE_MODE=clone TEST_DATABASE_TMPFS=false TEST_DATABASE_TIMEOUT_MINUTES=10 bash scripts/test-database.sh -run '^TestSaaSForgeCurrentMainline$'` 通过。
- 主线 E2E 覆盖邀请注册、OAuth、checkout、webhook、订阅状态重拉、credits、AI 回调与轮询、文件上传、内容发布和后台处置。
- `E2E_TEST_ARTIFACT_DIR=/tmp/saasforge-backend-e2e-20261129 node scripts/browser/run.mjs` 通过。
- `GOCACHE=/tmp/saasforge-final-audit-cache go test ./...` 通过。
- `GOCACHE=/tmp/saasforge-final-audit-cache go vet ./...` 通过。
- `bash scripts/check-saasforge.sh` 通过。
- `openspec validate --all --strict` 通过，5 个变更全部通过严格校验。

## 完整门禁限制

- `pnpm check` 未能启动工程门禁，pnpm 10.33.0 无法验证 npm registry signature。等价脚本入口已通过。
- 独立 `node --test scripts/browser/lifecycle.test.mjs` 的本地监听用例受当前环境 `EPERM` 影响。浏览器 runner 的 SaaSForge E2E 本身通过。
- 失败记录保留在本文件，未覆盖历史证据，也未修改与本变更无关的工作区改动。
