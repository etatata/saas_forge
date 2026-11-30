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

## 最终工程门禁

2026-11-30 在 macOS arm64、Node 24.15.0、pnpm 10.33.0、Go 1.25.5 下执行。下表时间均为 UTC。最终代码基线为 `bf5769b`，工作区中另有本任务之前的仓库规则改动和其他变更的规划文件。

| 基线 | 命令 | 开始 | 结束 | 退出码 | 结果 |
| --- | --- | --- | --- | --- | --- |
| `f4112a3` 加旧路由回归测试 | `pnpm --dir apps/web test` | 02:40:04 | 02:40:11 | 1 | 108/110，旧后台页面与未知语言段两项失败 |
| 同上 | `pnpm test:client` | 02:40:04 | 02:40:11 | 0 | 85/85 |
| 同上 | `pnpm web:typecheck` | 02:40:04 | 02:40:18 | 0 | 通过 |
| 同上 | `pnpm --dir apps/web lint` | 02:40:04 | 02:40:19 | 0 | 无警告 |
| 同上 | `openspec validate admin-internationalization --strict` | 02:40:04 | 02:40:05 | 0 | 通过 |
| 同上 | `git diff --check` | 02:40:04 | 02:40:04 | 0 | 通过 |
| `bf5769b` | `pnpm --dir apps/web test` | 02:41:57 | 02:41:59 | 0 | 110/110，含两项旧路由复验和后台聚焦测试 |
| `bf5769b` | `pnpm check` | 02:42:09 | 02:42:17 | 0 | 项目根目录输出 `Checks passed` |
| `bf5769b` | `pnpm --dir apps/web exec eslint lib/admin-locale.ts lib/surface.ts test/admin-locale-routes.test.ts` | 02:42:45 | 02:42:47 | 0 | 两个基线之间变动的 Web 文件均通过 |

根门禁覆盖架构与运行时依赖边界、OpenAPI 和生成类型、Go 包、Web 及 API client 类型检查、Web 全套测试。OpenAPI 保留一项已有警告，`GET /health/ready` 缺少 4XX 响应。两次代码基线之间未修改 API client，85 项测试结果继续适用。

六项 Chromium 场景通过，其中登录及受保护详情使用 HTTP 夹具。真实 Admin API 的会话入口返回 404，MFA 登录后签发 Admin Cookie 并跨语言恢复的验收仍待服务端接入。检查过程、请求路径和服务端装配依据见[浏览器与真实后台登录记录](2026-11-30-admin-locale-browser.md)。
