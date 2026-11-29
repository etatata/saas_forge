# remove-merchant-domain 通用 SaaS 验证记录

## 最终基线

- 任务实现提交包含 `010697e`、`0287c0a`、`4698b4c`、`01b0fca`、`73cbb7a`、`59ca233`、`4121216`、`52834d3`、`6465032` 和 `5c982cc`。
- OpenSpec 任务状态提交包含 `8dd9621`、`3ad915c`、`c05ad36`、`4500b27`，本次 5.6 状态与追溯记录随本文件提交。
- 工作区保留既有的 `AGENTS.md`、`docs/superpowers/specs/test.tmp` 和 `openspec/changes/themeable-frontend-system/**`，这些文件不属于本变更。
- 既有的 `docs/development/evidence/2026-11-29-remove-merchant-domain.md` 保留原始历史事实，本文件记录本次通用 SaaS 收敛结果。

## 聚焦验证

- `node scripts/check-user-domain-clean.mjs` 通过，active source 未发现 merchant、店映、video、marketing、storyboard、product-still 或 bailian。扫描覆盖 Python 文件，历史证据目录、历史迁移和明确的负向测试夹具使用排除清单。
- `node --test scripts/check-user-domain-clean.test.mjs` 通过，5 项测试通过。
- `node --test scripts/contracts-generic-surface.test.mjs` 通过，1 项测试通过。测试从自身文件位置解析仓库根目录，并已接入 `test:contracts` 与完整工程检查。
- `node --experimental-strip-types --test apps/web/test/*.test.ts` 通过，43 项测试通过。
- `node --experimental-strip-types --test packages/api-client/test/*.test.ts` 通过，81 项测试通过。
- `node .../pnpm.cjs test:contracts` 通过，4 项测试通过。
- `GOCACHE=/tmp/saasforge-final-go-cache go test ./internal/identity/usecase ./migrations-saasforge` 通过，覆盖公开注册登录校验和运行时迁移镜像。`0024_open_registration.sql` 已同步到 `backend/db/schema` 与 `backend/migrations-saasforge`，并由镜像集合测试防止遗漏。
- 公开注册、邀请注册、邮箱验证、CSRF、幂等和 workspace 初始化的身份测试通过。内存实现和 PostgreSQL 实现都在密码校验后返回未验证错误。

## 完整门禁

- `bash scripts/check.sh` 通过，退出码为 0。门禁包含 feature boundary、runtime persistence、active source、通用契约测试、OpenAPI lint、schema freshness、后端迁移与身份、HTTP、Admin、AI、filevault、platformruntime、API client 类型检查、Web 类型检查和 Web 测试。
- `openspec validate remove-merchant-domain --strict` 通过，17 项任务全部完成。
- `node .../pnpm.cjs contracts:check` 仍因 pnpm 10.33.0 在当前环境获取 registry signature 时失败。等价的 bundle 检查、OpenAPI 类型新鲜度、API client 类型检查和完整 `bash scripts/check.sh` 均已通过。

## OpenAPI lint 说明

OpenAPI lint 保留既有 health 路由缺少 4XX 响应的 warning，未导致门禁失败。当前 active source 和生成文件检查未发现已退役垂直能力。
