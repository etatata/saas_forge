# unify-locale-route-prefix 验证记录

## 基线

- Git 基线：`25127dd`
- 工作区：本变更已提交。另有并行的 `direct-localized-content-publishing` 未提交改动，验收时保留在工作区且未纳入本变更。
- 验证时间：2026-12-01，Asia/Shanghai。

## 已通过

- `openspec validate unify-locale-route-prefix --strict`
- `node --check scripts/browser/*.mjs`
- `(cd apps/web && node --experimental-strip-types --test test/*.test.ts)`，171/171
- `bash scripts/check.sh`，退出码 0，输出 `Checks passed`
- `cd apps/web && pnpm build --webpack`，退出码 0，Next 编译、TypeScript 检查和 81 个页面生成通过
- Go identity、User API、Admin API 和 E2E 定向测试
- Admin Host `/zh-CN/admin` 返回 200
- `/admin/zh-CN/users?tab=members` 和 `/admin/users?tab=members` 均返回 308，并定位到 `/zh-CN/admin/users?tab=members`

## 环境限制

- `pnpm check` 未进入项目检查。Corepack 无法验证 pnpm 10.33.0 的 registry 签名，报 `Refusing to run pnpm@10.33.0`。
- `TEST_DATABASE_PACKAGE=./internal/e2e TEST_DATABASE_TIMEOUT_MINUTES=15 bash scripts/test-database.sh -run '^TestAdminLocaleBrowser$'` 已创建临时数据库并完成迁移，但 Next dev 子进程在当前执行环境启动监听时返回 `listen EPERM`，因此真实浏览器 MFA 流程未完成。
- OpenAPI lint 仍报告既有 warning。workspace-files 路径存在歧义，health live/ready 缺少 4xx 响应。`bash scripts/check.sh` 未因此失败。
