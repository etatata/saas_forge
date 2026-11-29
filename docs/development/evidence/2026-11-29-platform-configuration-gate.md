# platform-configuration-center 验收记录

## 基线

- 变更：`platform-configuration-center`
- 实现提交：`d925053 feat: wire durable platform configuration`、`e66afd8 fix(platformconfig): preserve publish idempotency`
- 任务状态提交：`25ed76b chore(openspec): complete revision refresh task`
- 日期：2026-11-29

## 已执行检查

| 检查 | 结果 |
| --- | --- |
| `GOCACHE=/tmp/saasforge-final-audit-cache go test ./...` | 通过 |
| `GOCACHE=/tmp/saasforge-final-audit-cache go vet ./...` | 通过 |
| `bash scripts/check-saasforge.sh` | 通过，包含领域边界、runtime persistence、OpenAPI、生成类型、后端和 Web 检查 |
| `node --test scripts/contracts.test.mjs && node scripts/bundle-openapi.mjs --check` | 通过 |
| `./node_modules/.bin/tsc --noEmit --incremental false --pretty false --project apps/web/tsconfig.json` | 通过 |
| `openspec validate platform-configuration-center --strict` | 通过 |
| `git diff --check` | 通过 |
| `go test -tags=integration ./internal/platformconfig -run TestPostgresManagerPersistsAndPublishesConfiguration -count=1` | 在未设置 `TEST_DATABASE_URL` 时按约定跳过，代码已编译 |

## 受控验收限制

- `STORAGE_ACCEPTANCE_CONFIG` 与 `ALLOW_CLOUD_TEST_WRITES=true` 未配置，因此 R2 和 AWS S3 云端写入验收按测试约定跳过。
- 当前仓库没有 platform-config 专用 Playwright 用例，浏览器批次只能执行现有生命周期与前端用例。
- `pnpm check` 未能启动工程门禁，pnpm 10.33.0 无法验证 npm registry signature。等价脚本入口 `bash scripts/check-saasforge.sh` 已通过。
- 验收过程中未输出凭证、Cookie 或 provider secret。
