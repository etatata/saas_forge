# 语言下拉菜单浏览器验收

2026-11-30，北京时间。浏览器使用 Playwright Chromium，运行时为 Node 24.15.0。需求和页面映射见 [OpenSpec](../../../openspec/changes/use-language-dropdown/page-plan.md)，共享组件提交为 `58cb034`。

| 时间 | 检查 | 结果 |
| --- | --- | --- |
| 13:46:14–13:46:27 | `node_modules/.bin/playwright test scripts/browser/language-dropdown.spec.mjs --workers=1 --timeout=15000` | 旧界面退出 1。320px 下，中文定价页和后台登录页均能定位「语言」导航，找不到带有 `aria-expanded=false` 的原生按钮。 |
| 13:49:36–13:49:51 | `node_modules/.bin/playwright test scripts/browser/language-dropdown.spec.mjs scripts/browser/admin-internationalization.spec.mjs scripts/browser/user-auth-locale.spec.mjs --workers=1 --timeout=45000` | 新组件与真实页面下 16/16 通过，退出 0，15.0 秒。认证响应在这些路由回归用例中由 Playwright 提供。 |
| 本轮实现 | `openspec validate use-language-dropdown --strict` | 退出 0。 |

在 320px 的用户页头与后台登录页，从 Tab 键到达显示当前语言的按钮。Enter 和空格均可打开，链接包含可用的 href、lang 和 hreflang，当前项有 aria-current。两项链接完整位于视口内。Escape 恢复按钮焦点，Tab 离开控件与点按外部标题均收起列表。点击当前项保留 URL 和浏览器历史长度，页面未发起文档导航请求。选择另一项进入本端对应语言。另覆盖旧后台邀请重定向、受限导航、动态详情筛选条件、成功和失败的登录返回路径、OAuth 回调与魔法链接的消费竞态。

## 真实会话专项

使用隔离 PostgreSQL、正式 User/Admin API、临时 Next 服务和 Chromium。三项均通过了各自的行为断言。日志目录位于本机忽略的 `.local/saasforge-e2e/`，两轮退出后均已确认移除临时测试进程、数据库容器和卷。

| 本地时间与运行标识 | 命令与退出状态 | 观察结果 |
| --- | --- | --- |
| 13:50:06–13:53:38，`2026-11-30T05-50-06.727Z-29926` | `GIN_MODE=release node scripts/browser/run.mjs --language-dropdown`，退出 1，212.107 秒 | `TestAdminLocaleBrowser` 通过，43.61 秒。实际邀请、验证与重置流程带回原邮件参数，MFA 登录后同一 Admin cookie 能访问切换后的详情、查询与返回入口。后台配置用例 `TestProjectStorageBrowser` 通过，86.19 秒，包括语言切换、再次 MFA 确认、探测、发布和回退。用户用例在 Next 就绪阶段超时，65.20 秒，本轮未进入用户行为检查。 |
| 13:53:00–13:54:26，`2026-11-30T05-53-00.329Z-30393` | `GIN_MODE=release node scripts/browser/run.mjs --user-locale`，退出 0，86.306 秒 | `TestUserLocaleBrowser` 通过，69.92 秒。在 320px 和 375px 用键盘选项切换，于公开首页、定价、动态博客、邀请与登录保留允许参数。密码登录后的非默认空间团队详情保留 tab 及**重复的 filter**，会话 cookie 延续，非成员仍被拒。延迟兑换中的魔法链接只消费一次，受控 OAuth 回调隐藏切换入口，认证后进入正确空间。 |

## 工程门禁

以下时间为北京时间，运行时为 Node 24.15.0。

| 时间与基线 | 命令 | 结果 |
| --- | --- | --- |
| 13:49:33–13:49:43，共享组件工作区 | 语言控件 SSR 用例、`pnpm web:typecheck`、`pnpm --dir apps/web lint` | SSR 4/4，类型和 lint 退出 0。lint 提示已有工作空间文件预览直接使用 img。 |
| 13:56:57–13:57:30，`c0e40f7` | `pnpm check` | 退出 1，Web 121/122。后台渲染测试的图标替身缺少 Check 导出，套件载入失败。改用真实图标组件后，受影响的 7 项测试全部通过。 |
| 14:01:42–14:02:14，`07cef27` | `pnpm check` | 退出 0，耗时 32.37 秒。Web 124/124，契约 2/2。OpenAPI 仍提示上传会话与文件授权的路径模板可能重叠，以及健康探针缺少 4XX 响应。 |
