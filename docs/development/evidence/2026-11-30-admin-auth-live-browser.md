# Admin 认证与双语浏览器验收

2026-11-30，Asia/Shanghai。本记录承接[后台国际化浏览器复验](2026-11-30-admin-locale-browser.md)中实际 Admin API 返回 404 的问题。验收使用 Node 24.15.0、Playwright 1.56.1、Chromium、临时 Docker PostgreSQL 17.5、按当前 SQL 迁移的独立数据库、由 platformruntime 装配的 Admin 和 User HTTP 路由及 Next.js 开发服务器。Next 的独立临时目录、进程和本地测试邮箱均由测试创建。

## 运行结果

| 命令与基线 | 起止时间 | 结果 |
| --- | --- | --- |
| 临时数据库脚本运行新增的 TestAdminLocaleBrowser，接入认证前的运行时 | 10:46–10:47 | 退出 1。匿名 session 期望 401，实际 404。 |
| 接入后的临时数据库与浏览器聚焦复验 | 10:54–11:02 | 初次在测试中调用运行时未暴露的账号管理端口导致编译失败；后续遇到缺少 Origin 的直接请求 403、Next 探针使用错误的 Host、人工预置挑战不能启动激活。改为提供正确来源、使用实际 Host 并通过 InviteLegacyAdmin 发送邀请。 |
| `node scripts/browser/run.mjs`，临时库全套 E2E | 11:02:30–11:03:36 | 后台浏览器专项通过，耗时 53.46 秒。组合命令退出 1，独立的 TestSaaSForgeCurrentMainline 在首个 user 注册夹具处期待 201，实际 400。记录目录为 `.local/saasforge-e2e/2026-11-30T03-02-30.340Z-83736`。 |
| `GIN_MODE=release node scripts/browser/run.mjs --admin-locale`，工作区基线 `e319955` 加本批认证与测试改动 | 11:04:36–11:05:36 | 退出 0。后台浏览器专项通过，耗时 46.77 秒；整个命令耗时 59.58 秒。result.json 记录 `databaseAndTestStopped=true`。记录目录为 `.local/saasforge-e2e/2026-11-30T03-04-36.847Z-84546`。 |

## 已验证的行为

- 操作员通过正常预置或既有账号邀请流程生成邮件。测试邮箱接收实际邮件发送适配器的请求，并将默认中文的验证、重置及激活链接交给 Chromium。浏览器逐页切换为英文，在原 token 下完成邮箱验证、密码重置和首次绑定 MFA。
- 登录前，浏览器持有由真实 User API 签发的普通用户会话。Admin session 请求返回 401，普通站点上的后台登录路径返回 404。
- 受邀账号通过真实密码和新时段的六位动态码登录，返回原英文动态路径及查询。该账号持有 user.read，后台导航可见用户空间并隐藏 AI 调用入口。此条验证受限账号的返回路径与权限过滤；有读取权限的 AI 调用详情由上份浏览器复验记录覆盖。
- 浏览器检查仅限后台主机的 HttpOnly、SameSite=Lax 会话 Cookie。切换中文后保留同一 Cookie，后台概览的用户空间入口可见，session 响应包含原账号与权限。通过页面退出后 Admin session 返回 401。
- 运行器通过 stdin 在测试进程之间传递临时凭据。测试过程不录屏、不保存 trace 或页面截图；浏览器错误仅记录阶段与异常类型。外部邮件服务由本地收件端替代，普通用户使用临时库中的已验证账号夹具。
