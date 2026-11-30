# 全局语言切换工程验收

2026-11-30 在代码提交 `365af17` 执行验收，包含真实用户浏览器测试 `e82dba4` 及登录深链、魔法链接处理修复。环境为 macOS arm64、Node 24.15.0、pnpm 10.33.0、Go 1.25.5、OpenSpec 1.16.0。表内时间均为 UTC。

| 命令 | 开始 | 结束 | 退出码与结果 |
| --- | --- | --- | --- |
| `node --experimental-strip-types --test apps/web/test/{locale-auth-routes,locale-switcher-render,locale-switching,locale-document-language,user-locale-smoke}.test.ts` | 03:27:23 | 03:27:24 | 0，21/21 |
| `pnpm --dir apps/web lint` | 03:27:23 | 03:27:30 | 0，无警告 |
| `pnpm web:typecheck` | 03:27:23 | 03:27:28 | 0 |
| `openspec validate global-locale-switcher --strict` | 03:27:23 | 03:27:24 | 0 |
| `git diff --check 6ffb21c..365af17` | 03:27:23 | 03:27:23 | 0 |
| `pnpm check` | 03:27:54 | 03:28:02 | 0，Web 115/115，输出 `Checks passed` |

OpenAPI lint 与生成检查仍提示健康探针缺少 4XX 响应。对照 `9d4d196..365af17`，API client、根包声明与锁文件无改动，沿用此前的 [85 项 API client 测试结果](2026-11-30-admin-locale-gate-recovery.md)。

Chromium、真实 User API 与 PostgreSQL 的验收覆盖中英文登录深链、成员权限、移动端键盘切换和并发魔法链接兑换。最初的浏览器断言误匹配 Next 的播报区域，限定页面主区域后复验通过。[真实浏览器验收记录](2026-11-30-user-locale-live-browser.md)
