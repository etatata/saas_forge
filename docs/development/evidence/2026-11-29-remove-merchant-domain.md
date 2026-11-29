# remove-merchant-domain 验证记录

## 最终基线

- 变更提交为 `ee113af`、`8036780` 和 `24a56ae`。
- 工作区保留既有的 `AGENTS.md`、`docs/superpowers/specs/test.tmp` 和 `openspec/changes/themeable-frontend-system/**`，这些文件不属于本变更。

## 验证结果

- `openspec validate remove-merchant-domain --strict` 通过。
- `GOCACHE=/tmp/saasforge-final-go-cache go test ./...` 在 backend 通过。
- 临时 PostgreSQL 17.5 验证 0021、0022、0023，成功切换、未解析行阻断、迁移回放、旧表清理和 checksum 通过。0021、0022、0023 的两套 migration 文件字节一致。
- `go test ./cmd/check-domain-imports -run '^TestCanonicalMigrationDirectoryIsChecked$' -count=1 -v` 通过。
- `PATH=/Users/ll/.nvm/versions/node/v24.15.0/bin:$PATH pnpm contracts:check` 通过。
- `PATH=/Users/ll/.nvm/versions/node/v24.15.0/bin:$PATH pnpm test:contracts` 通过，3 项测试通过。
- `PATH=/Users/ll/.nvm/versions/node/v24.15.0/bin:$PATH pnpm web:typecheck` 通过。
- `PATH=/Users/ll/.nvm/versions/node/v24.15.0/bin:$PATH node --experimental-strip-types --test apps/web/test/*.test.ts packages/api-client/test/*.test.ts` 通过，122 项测试通过。
- `PATH=/Users/ll/.nvm/versions/node/v24.15.0/bin:$PATH pnpm check` 通过，退出码为 0。
- `node scripts/check-user-domain-clean.mjs` 通过，active source 未发现 merchant 或店映标识符。
- 浏览器验收确认 `/` 跳转到 `/zh-CN`，`/zh-CN` 和 `/zh-CN/login` 正常渲染，`/fr-FR/login` 与 `/login` 返回 404。

OpenAPI lint 保留 6 条既有 warning，涉及 health 路由缺少 4XX 响应和 storyboard 条件字段说明。它们未导致门禁失败。
