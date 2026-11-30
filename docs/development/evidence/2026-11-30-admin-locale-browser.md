# 后台国际化浏览器复验

2026-11-30，Asia/Shanghai。起始基线为 `132d544`。使用仓库内的 Next.js 16.4.5 开发服务器、独立的 `admin.localhost:3000` 和 `localhost:3000`、Playwright 1.56.1 与 Chromium。最终浏览器运行使用 Node 24.15.0。

## 页面与身份边界

1. 实现前在真实页面运行三个 Playwright 场景，10:25:34 结束，退出 1。激活、重置页没有语言切换入口，动态详情的客户端无法进入登录流程。额外的路由单测复现了旧入口接受指向用户端的 `returnTo`。
2. 修复后的三个原场景在 10:28:05 全部通过，耗时 6.5 秒。扩展初始 HTML 断言时，直接页面检查通过，canonical 断言因检查原始相对属性而失败。改用浏览器解析后的链接地址验证同源 canonical。
3. 最终命令为 `node_modules/.bin/playwright test scripts/browser/admin-internationalization.spec.mjs --workers=1 --timeout=45000 --output=/private/tmp/saasforge-admin-locale-final --reporter=line`。10:32:01–10:32:06，退出 0，四个场景通过。覆盖旧激活链接的 308 与编码后的 token、中英文激活/重置/验证页面、user host 拒绝后台访问、初始 HTML 语言、页面标题、noindex 与 canonical。深层页面从其他 audience 被拒绝开始，经过登录表单、MFA 字段和 CSRF 请求后回到原路径，并使用语言开关保留资源 ID、查询与权限过滤。此场景用 Playwright 注入 Admin 会话、CSRF 与登录 HTTP 响应；页面、路由和 proxy 均为项目真实入口。
4. Node 24.15.0 下的 Admin 认证、路由、metadata、Shell、表单与会话边界单测最终为 37/37，退出 0。此前的 Shell 单测载入器处理 CommonJS 相对路径失败，修正后复验通过。对本次改动的 Next 页面与相关组件执行 ESLint，退出 0。
5. 以下 Go 专项覆盖账户启用、单次 token、MFA、防重放、step-up、CSRF、会话隔离及默认邮件语言，三个包均通过。此检查使用包内测试夹具。

```sh
cd backend
go test ./internal/identity ./internal/identity/usecase ./internal/httpapi/admin -count=1 -run 'Test(ConsoleProvisionedAdminActivatesWithMFAAndLogsInWithFreshCode|ActivationLinkExpiresAndResendInvalidatesOlderLink|AdminMFAReplayPermissionRefreshAndStepUp|AdminHighRiskOperationsRequireRecentReauthentication|UserSessionIsolationLogoutAndDisable|AdminEmailLinksUseDefaultChineseLocale|EmailVerificationAndPasswordResetAreSingleUse|UserAdminWriteRequiresFreshMFAAndCSRF)$'
```

## 真实后台登录的条件

同日 10:30–10:32，匿名 `GET /api/v1/admin/auth/session` 经本机 Next 代理以及直连 Go Admin API 的 `127.0.0.1:8081` 均返回 HTTP 404。有效 MFA 登录、签发真实 Admin Cookie 并跨语言恢复的整链路验收仍受此运行时缺口阻塞。

现行 [OpenAPI](../../../contracts/openapi/root.yaml) 声明 Admin auth 的十条路径。[Admin API 入口](../../../backend/cmd/admin-api/main.go) 和容器使用同一个 [运行时 router](../../../backend/internal/platformruntime/router.go)。它装配的 [Admin HTTP adapter](../../../backend/internal/httpapi/admin/routes.go) 读取已有的签名 Admin Cookie 做授权，但没有注册上述认证端点。[现行身份服务装配](../../../backend/internal/bootstrap/bootstrap.go) 使用的 [PgxAuthService.Login](../../../backend/internal/identity/infra/pgx_auth.go) 读取用户端账号并签发用户端会话。仓库内的 Admin 领域方法和测试仍须通过匹配当前持久化、MFA 与 Admin Cookie 边界的 HTTP 入口接入。切换本机端口或操作者账号无法补足缺失的路由。

## 旧路由与有权访问的动态详情

在 `b3311c9` 上新增失败优先测试。10:38:51，Playwright 对真实 Next 代理的旧 `/admin/ai-calls` 请求收到 404，测试退出 1。路由单测也发现未登记的 `/admin/fr/users` 被重定向。修复后按已登记的后台导航和认证入口匹配旧路径。

- `node --test apps/web/test/{admin-locale-routes,admin-integration-smoke,surface}.test.ts` 通过 17/17，退出 0。其中一项从 App Router 读取 22 个旧页面，逐一核对默认语言目标、重复查询参数及主机隔离。
- 11 月 30 日 10:40:29–10:40:36，Node 24.15.0 在集成至 `f4112a3` 的工作区执行 `node_modules/.bin/playwright test scripts/browser/admin-internationalization.spec.mjs --workers=1 --timeout=45000 --output=/private/tmp/saasforge-admin-legacy-green --reporter=line`，6/6 通过，退出 0。真实代理对旧 AI 调用列表、带编码资源 ID 和重复查询参数的详情均返回 308，两个未知 locale 均返回 404。
- 新增 Chromium 场景从旧详情页进入，通过只读 API 夹具提供 `ai_call.read` 会话及单一 workspace 的调用记录。中文页面和切换后的英文页面均向同一无 locale 的 API 发送 GET，attempt 路径与 workspace 参数匹配。页面显示相同的 attempt、workspace、job、供应商和模型，返回列表链接保留原 job 筛选。此前仅具 `user.read` 的场景仍验证权限过滤。
