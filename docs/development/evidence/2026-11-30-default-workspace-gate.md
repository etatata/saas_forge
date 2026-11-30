# 默认工作空间工程门禁

2026-11-30，macOS arm64、Node 24.15.0、pnpm 10.33.0、Go 1.25.5、OpenSpec 1.16.0。以下均为仓库根目录运行时间，使用 UTC。

| 源码基线 | 命令 | 起止 | 退出码及结果 |
| --- | --- | --- | --- |
| `e74aba9` | `pnpm check` | 03:53:46–03:54:00 | 1，Web 121/122，既有语言 smoke 仍匹配旧会话守卫签名 |
| `e74aba9` | `pnpm --dir apps/web lint` | 03:53:46–03:53:54 | 0 |
| `e74aba9` | `openspec validate workspace-default-navigation --strict` | 03:53:46–03:53:47 | 0 |
| `4af80b0` 的测试修复 | `node --test apps/web/test/{user-locale-smoke,default-workspace-entry}.test.ts` | 03:55:00–03:55:00 | 0，5/5 |
| `4af80b0` 的测试修复 | `pnpm --dir apps/web exec eslint test/user-locale-smoke.test.ts` | 03:55:00–03:55:02 | 0 |
| `4af80b0` | `pnpm check` | 03:55:45–03:55:55 | 0，Web 122/122，输出 `Checks passed` |
| `4af80b0` | `openspec validate workspace-default-navigation --strict` 和 `git diff --check a37c496..4af80b0` | 03:55:45–03:55:45 | 均为 0 |

首次门禁中，旧断言要求首页只将 locale 传入会话守卫。现在的首页还传入 section 与查询参数，以便会话失效后保留返回地址。`4af80b0` 将断言更新为此调用，并对中文和英文实际计算登录地址与带查询参数的 returnTo。完整 OpenAPI 检查继续报告健康探针未声明 4XX 的既有提示。

真实 Chromium、User API 和 PostgreSQL 通过密码登录、OAuth、魔法链接、首个个人空间、失效偏好、切换后跨会话读取和双语团队授权场景。`e74aba9` 随后修复在过期会话重新登录时保留查询参数和片段，补充的 Chromium 夹具套件 8/8（6.9 秒），session-boundary 10/10，Web 与 API client 类型检查均返回 0。 [真实浏览器记录](2026-11-30-default-workspace-browser.md)

Go、TypeScript、路由、三轮 PostgreSQL 并发专项，以及 14 个旧 identity SQL 夹具在两个基线上的相同失败，详见[聚焦验证记录](2026-11-30-default-workspace-focused.md)。
