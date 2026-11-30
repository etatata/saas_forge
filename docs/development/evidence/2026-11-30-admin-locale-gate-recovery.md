# 后台国际化门禁失败与局部复验

## 首次验收

2026-11-30 01:28:43–01:31:17 UTC，后台国际化验收使用 `ad7ed9d`。后台聚焦测试 22 项、Web 测试 70 项、API client 测试 84 项以及 `bash scripts/check.sh` 通过。前端 ESLint 返回 4 个错误、2 个警告。魔法链接登录、Credits、AI 目录与 AI 运行列表的 effect 同步设置了加载状态。工作空间邀请的回调漏掉了 locale 依赖，设置页留有失效的规则豁免。默认 PATH 中的 pnpm 获取 registry 签名失败，`pnpm check` 在进入工程脚本前退出。该批次未通过任务 7.2。

## 复现与修复验证

在 `132d544` 工作区复现了上述四个 effect 错误。新增服务端渲染用例复现了带一次性 token 的页面在水合前仍可提交邮箱表单。修复后用例验证初始输入框禁用且 token 不出现在表单 HTML 中。2026-11-30 02:31 UTC，身份、会话边界与用户控制台聚焦测试共 26 项通过。

本机 Node 24.15.0 附带的 Corepack 已缓存项目声明的 pnpm 10.33.0。将该 Node 的 bin 加入 PATH 后，`pnpm --version` 返回 10.33.0。以下命令在 `69b4548` 加并行工作区修正上执行，日期均为 2026-11-30，时间均为 UTC。

| 命令 | 开始 | 结束 | 退出码 | 结果 |
| --- | --- | --- | --- | --- |
| `node --experimental-strip-types --test apps/web/test/admin-accounting-locale.test.ts apps/web/test/admin-account-console-locale.test.ts apps/web/test/admin-messages.test.ts packages/api-client/test/admin-internationalization.test.ts` | 02:31:41 | 02:31:42 | 0 | 12 项通过 |
| `pnpm test:client` | 02:31:41 | 02:31:43 | 0 | 85 项通过 |
| `pnpm web:typecheck` | 02:31:41 | 02:31:51 | 0 | Web 类型检查通过 |
| `pnpm --dir apps/web lint` | 02:31:41 | 02:31:53 | 0 | 0 个错误、0 个警告 |
