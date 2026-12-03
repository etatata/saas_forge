# 管理员 MFA 与内容发布安全边界验证

## 范围

本记录覆盖管理员高危重新验证、博客和产品文档直接发布，以及内容归档和撤回。管理员重新验证只提交 6 位 MFA 验证码。直接发布保留后台会话、来源、CSRF、`content.publish` 权限和审计，归档与撤回继续要求新鲜的管理员 MFA 会话。

## 聚焦验证

```text
(cd backend && GOCACHE=/tmp/saasforge-go-cache go test ./internal/httpapi/admin ./internal/identity)
node --test packages/api-client/test/*.test.ts
pnpm --dir apps/web test --test-name-pattern='localized content publish does not run through step-up|admin step-up submits only a six-digit MFA code|admin security form submits only MFA code'
./node_modules/.bin/tsc --noEmit --pretty false -p packages/api-client/tsconfig.json
./node_modules/.bin/tsc --noEmit --incremental false --pretty false --project apps/web/tsconfig.json
node scripts/bundle-openapi.mjs --check
node_modules/.bin/openapi-typescript contracts/openapi/openapi.yaml -o packages/api-client/src/schema.d.ts --check
node_modules/.bin/redocly lint contracts/openapi/root.yaml
```

Go、前端专项和两个 TypeScript 类型检查通过。OpenAPI bundle 与生成类型保持新鲜，Redocly 校验通过并保留仓库既有的两个 warning。api-client 全量测试中 `identity-contract.test.ts` 仍有一项既有路径断言失败，失败项与本次管理员 MFA schema 无关。

## 集成门禁

由子 agent 在当前集成工作区执行 `bash scripts/check.sh`，退出码为 0。后端、Web TypeScript、Web 测试 196/196、OpenAPI 和生成类型检查均通过，输出为 `Checks passed`。`pnpm check` 外层命令在 Corepack 校验 `pnpm@10.33.0` 的 registry 签名阶段被环境阻断，未进入项目脚本，因此采用等价脚本结果作为完整门禁证据。OpenSpec 严格校验通过：

```text
openspec validate direct-localized-content-publishing --strict
openspec validate wire-admin-auth-runtime --strict
```

## 浏览器验收

尝试运行 `node scripts/browser/run.mjs --admin-locale`，隔离 PostgreSQL 和 Admin API 启动后，Next.js 在启动阶段退出，命令退出码为 1。失败日志保存在 `.local/saasforge-e2e/2026-12-03T04-15-10.180Z-54667/e2e.log`，当前环境未能完成博客和文档的真实登录、双语发布、读取和归档验收。历史成功的 Admin MFA、locale 和会话隔离浏览器证据仍保留在 `.local/saasforge-e2e/2026-12-02T20-27-14.848Z-32422`，不覆盖本次内容发布链路。

## 行为结果

- `/api/v1/admin/auth/reauth` 接受仅包含 `code` 的请求体，密码字段被拒绝。
- 管理员登录、激活、修改密码和用户端重新验证继续使用密码语义。
- 博客和产品文档直接发布在没有新鲜 step-up 的后台会话中仍可执行。
- 内容归档和撤回在没有新鲜 step-up 时被拒绝。
- 站点设计及其他高危后台写操作继续要求 MFA step-up。

## 已知运行条件

真实浏览器登录、生产邮件和外部对象存储未纳入本轮聚焦验证。历史直接发布证据保留原始的 MFA step-up 结果，本记录描述本次安全边界变更后的验证。
