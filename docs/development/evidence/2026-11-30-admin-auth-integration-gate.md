# 后台认证与国际化集成门禁

2026-11-30 在提交 `9d4d196` 验收 `wire-admin-auth-runtime` 与 `admin-internationalization`。环境为 macOS arm64、Node 24.15.0、pnpm 10.33.0、Go 1.25.5 和 OpenSpec 1.16.0。下表时间为 UTC。

| 命令 | 开始 | 结束 | 退出码与结果 |
| --- | --- | --- | --- |
| `pnpm check` | 03:07:04 | 03:07:16 | 0，`Checks passed`，Web 110/110 |
| `openspec validate admin-internationalization --strict` | 03:07:04 | 03:07:04 | 0 |
| `openspec validate wire-admin-auth-runtime --strict` | 03:07:04 | 03:07:04 | 0 |
| `git diff --check bf5769b..9d4d196` | 03:07:04 | 03:07:04 | 0 |

根门禁覆盖生产依赖边界、OpenAPI 与生成类型、Go 包及 Web 和 API client 类型检查。OpenAPI 对 `GET /health/ready` 保留既有的 4XX 响应警告。`bf5769b..9d4d196` 之间 Web 及 API client 源码、测试均无差异，Web ESLint 与 85 项 API client 测试沿用[前端门禁记录](2026-11-30-admin-locale-gate-recovery.md)。

在一次性 PostgreSQL 17 空库，`go test ./internal/identity/infra -run '^Test(LegacyAdminUpgradesAndEnrollsOnce|CanonicalAdminCredentialsPersistAndRevoke)$' -count=1 -v` 两项通过。覆盖 0024 旧账号迁移后保留 ID 和权限、并发邀请只发一封邮件、MFA 验证、跨实例会话、同账号不同会话的重新验证隔离、密码重置与撤销。测试结束后删除专用数据库。

后台浏览器专项通过真实的 Next、Admin API、User API、PostgreSQL 和本地邮件端完成登录、MFA、切换语言及会话隔离。组合 E2E 中独立的普通用户注册夹具仍返回 400，后台专项单独执行退出 0。复现时间、命令和清理结果见[真实浏览器记录](2026-11-30-admin-auth-live-browser.md)。

独立的历史架构检查曾在 `7d6d8e7` 原始源码和本批身份适配中同时报告问题。`check-domain-types.sh` 两次给出相同的 5 项已有 SQL 类型暴露，`test-domain-imports.sh` 均在 `assets:explore_actions` 用例失败。`check-domain-imports.sh` 均报告既有跨域 SQL 和 HTTP 依赖。本次为三个新增身份表设置的六项写入归属正反例通过。根门禁内的现行架构检查通过。
