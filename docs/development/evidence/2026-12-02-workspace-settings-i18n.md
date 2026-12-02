# workspace-settings 国际化验证证据

## 范围

本记录覆盖用户端工作空间设置、团队与访问、工作空间文件、受限空间提示、成员费用上限和访问边界。验证保留 `/zh-CN`、`/en-US` 路由、当前空间权限和未授权空间的阻断行为。

## 自动化验证

在当前提交基线上运行以下专项检查。

```text
node --experimental-strip-types --test apps/web/test/workspace-settings-i18n.test.ts
node --experimental-strip-types --test packages/api-client/test/workspace-store.test.ts packages/api-client/test/team-store.test.ts packages/api-client/test/session-boundary.test.ts
./node_modules/.bin/tsc --noEmit --incremental false --pretty false --project apps/web/tsconfig.json
git diff --check
bash scripts/check.sh
pnpm --dir apps/web build --webpack
openspec validate localize-workspace-settings --strict
```

- 工作空间消息完整性、中文残留、Store 消息边界、文件区、受限状态、费用上限和日期格式测试通过。
- `workspace-store.test.ts`、`team-store.test.ts` 和 `session-boundary.test.ts` 共 26 项通过。
- Web TypeScript 检查通过，差异空白检查通过。
- `bash scripts/check.sh` 通过，完整 Web 测试 180 项通过。输出保留仓库已有的两个 OpenAPI 警告，不影响退出状态。
- `pnpm --dir apps/web build --webpack` 通过，生成 81 个页面。
- `openspec validate localize-workspace-settings --strict` 通过。
- `pnpm` 入口因 Corepack 无法验证 `pnpm@10.33.0` 的 registry signature，使用仓库已有 `node_modules/.bin/tsc` 完成等价 TypeScript 检查。

## 浏览器验收

在本地开发服务和已有用户会话下完成真实页面读取。

- `/en-US/app/workspaces/cdda1dc9-e9ee-460b-8b90-d9fb461e88b7/settings` 显示英文空间设置、空间文件、当前空间信息、角色和操作文本。
- `/zh-CN/app/workspaces/cdda1dc9-e9ee-460b-8b90-d9fb461e88b7/settings` 显示中文对应内容。
- `/en-US/app/workspaces/cdda1dc9-e9ee-460b-8b90-d9fb461e88b7/settings/team` 显示英文团队与访问、成员状态、角色、邀请和权限提示。
- `/zh-CN/app/workspaces/cdda1dc9-e9ee-460b-8b90-d9fb461e88b7/settings/team` 显示中文对应内容。
- 使用未授权的工作空间标识访问两种 locale 的设置页。英文显示 `The workspace does not exist or you no longer have access.`，中文显示 `空间不存在或你已无权访问。`，两页均提供当前 locale 的重试、返回控制台和登录入口。

## 限制

当前本地会话只有空间所有者身份，没有额外受限账号。受限空间和费用上限路径由组件专项测试覆盖，未通过浏览器修改本地数据制造额外账号状态。
