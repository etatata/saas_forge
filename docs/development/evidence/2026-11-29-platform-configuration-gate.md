# platform-configuration-center 验收记录

## 基线

- 变更：`platform-configuration-center`
- 实现提交：`3dec840 feat(platformconfig): refresh runtime snapshots by revision`
- 任务状态提交：`25ed76b chore(openspec): complete revision refresh task`
- 日期：2026-11-29

## 已执行检查

| 检查 | 结果 |
| --- | --- |
| `GOCACHE=/tmp/saasforge-platform-cache go test ./internal/platformconfig -count=1` | 通过，包含两个独立 runtime registry 收敛到同一 revision 的测试 |
| `GOCACHE=/tmp/saasforge-platform-cache go test ./internal/platformconfig ./internal/platformruntime ./internal/bootstrap ./internal/filevault/storage ./internal/identity ./internal/notification ./internal/e2e -count=1` | 平台配置、bootstrap、storage、notification 和 e2e 通过。platformruntime 与 identity 的 httptest 监听因当前环境 `EPERM` 失败 |
| `GOCACHE=/tmp/saasforge-platform-cache go vet ./...` | 子代理复验通过 |
| `openspec validate platform-configuration-center --strict` | 通过 |
| `git diff --check` | 通过 |
| `node --test scripts/browser/lifecycle.test.mjs` | 9/10 通过。监听 `127.0.0.1` 的用例因环境 `EPERM` 失败 |
| `TEST_DATABASE_PACKAGE=./internal/database TEST_DATABASE_FIXTURE_MODE=schema bash scripts/test-database.sh` | PostgreSQL 容器启动成功，迁移与约束测试通过。历史转换测试因现有迁移基线顺序错误失败 |

## 受控验收限制

- `STORAGE_ACCEPTANCE_CONFIG` 与 `ALLOW_CLOUD_TEST_WRITES=true` 未配置，因此 R2 和 AWS S3 云端写入验收按测试约定跳过。
- 当前仓库没有 platform-config 专用 Playwright 用例，浏览器批次只能执行现有生命周期与前端用例。
- `go test ./...`、`pnpm check` 和完整领域门禁仍受仓库已有 runtime legacy workspace/store 依赖、pnpm registry signature、监听权限和历史迁移基线问题影响。
- 验收过程中未输出凭证、Cookie 或 provider secret。
