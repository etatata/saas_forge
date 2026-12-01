# Tasks

## 1. 基线盘点与依赖准备

- [x] 1.1 盘点用户端、公开站点和 Admin 的固定文案、旧消息入口、格式化调用、locale 导航和相关测试，输出迁移清单并用 `rg` 验证引用范围，提交该任务独立 Git commit。
- [x] 1.2 先编写 locale 消息加载、namespace 完整性、参数占位符和非法 locale 的失败测试，运行前端专项测试确认按预期失败，提交该任务独立 Git commit。
- [x] 1.3 添加与 Next.js 16.4.5、React 19.3.1 兼容的 `next-intl` 依赖并锁定版本，运行依赖安装、TypeScript 检查和最小构建验证版本可用，提交该任务独立 Git commit。

## 2. 用户端国际化运行时

- [x] 2.1 实现固定 locale loader、`i18n/request.ts`、用户端 routing 和 navigation 基础模块，运行 locale 配置与消息加载测试验证 `zh-CN`、`en-US` 和非法 locale 行为，提交该任务独立 Git commit。
- [x] 2.2 先为现有 `proxy.ts` 的 Host、API、静态资源、CSP、用户端 locale middleware 组合和后台路径绕过编写失败测试，确认新 redirect 顺序和请求头边界未满足，提交该任务独立 Git commit。
- [x] 2.3 组合 `next-intl` middleware 与现有 Proxy，固定 `localePrefix: "always"` 和 `localeDetection: false`，验证 `/zh-CN/**`、`/en-US/**`、`/admin/{locale}/**`、API、静态资源、Host 和 CSP 测试通过，提交该任务独立 Git commit。
- [x] 2.4 在用户端 locale layout 接入 `NextIntlClientProvider`，为 Server/Client Component 建立测试 Provider 和格式化入口，验证首屏 HTML `lang`、服务端文案、客户端交互文案、日期、数字、货币和复数测试通过，提交该任务独立 Git commit。

## 3. 用户端与公开站点消息迁移

- [x] 3.1 创建 `messages/zh-CN.json` 与 `messages/en-US.json` 的稳定 namespace 和 key 结构，补充消息完整性检查，验证两种 locale 的必需 key 和参数占位符一致，提交该任务独立 Git commit。
- [x] 3.2 先为用户 Sidebar、Console、workspace、billing、notifications、account 和 auth 页面编写两种 locale 的失败渲染测试，确认硬编码文案和错误码展示未满足要求，提交该任务独立 Git commit。
- [x] 3.3 迁移用户端固定文案、API 错误 code、空状态、表单反馈和格式化调用，验证用户端代表路径在两种 locale 下无中文残留且保留现有会话和权限行为，提交该任务独立 Git commit。
- [x] 3.4 迁移公开站点固定文案和适用 metadata，保留 `site-config.ts`、CMS locale 字段、canonical、hreflang、sitemap、robots 和 JSON-LD 数据边界，运行公开页面测试验证英文页面和 SEO 输出，提交该任务独立 Git commit。
- [x] 3.5 将用户端普通链接逐步迁移到 locale-aware navigation，并保留 `localeSwitchPath` 的认证参数 allowlist、内部 `returnTo` 转换和 OAuth callback 边界，验证 workspace 深链接、筛选参数、登录回跳和外部跳转拒绝测试通过，提交该任务独立 Git commit。
- [ ] 3.6 为 `/[locale]/app/account` 补齐 `userConsole.account` 的中英文固定文案，接入现有 locale 下拉切换并覆盖错误 code、异步反馈、查询参数保留和会话保持测试；保持 profile `uiLocale` 后端契约不变，提交该任务独立 Git commit。

## 4. Admin 消息迁移与 URL 兼容

- [x] 4.1 先为 `/admin/{locale}` 的消息 Provider 适配、metadata、HTML `lang`、后台语言切换和旧 `/admin/**` 入口编写失败测试，确认现有 Admin session、权限、CSRF、MFA 和 step-up 边界未被改变，提交该任务独立 Git commit。
- [x] 4.2 建立 `admin` namespace 兼容 Provider，将旧 `AdminMessages` 按域映射到 `next-intl`，验证认证页、AdminShell、AdminBoundary、导航和错误映射在两种 locale 下渲染，提交该任务独立 Git commit。
- [x] 4.3 按 auth、shell、navigation、console-kit 和业务域迁移 Admin 固定文案，保留 `adminLocalePath`、`localizedAdminHref`、`adminSwitchPath` 和 noindex，验证后台深链接、查询参数、权限过滤和资源 ID 不变，提交该任务独立 Git commit。
- [x] 4.4 删除已迁移且无引用的旧 Admin catalog 和 Provider，运行 Admin locale、metadata、认证回跳和完整消息目录测试，提交该任务独立 Git commit。

## 5. 收敛与集成验收

- [x] 5.1 删除已无引用的 `lib/messages.ts`、重复 locale 读取和用户端旧翻译入口，运行 `rg`、TypeScript 检查和 lint 验证没有残留导入，提交该任务独立 Git commit。
- [x] 5.2 运行用户端、公开站点、Admin、Proxy、认证回跳和消息完整性聚焦测试，验证两种 locale 下页面、导航、格式化和错误码展示通过，提交该任务独立 Git commit。
- [ ] 5.3 使用真实登录流程验收 `/zh-CN/app/workspaces/{id}/ai`、`/en-US/app/workspaces/{id}/ai`、`/admin/zh-CN` 和 `/admin/en-US`，确认英文页面不出现用户端或后台固定中文残留，并保存验证证据，提交该任务独立 Git commit。
- [ ] 5.4 在稳定最终基线上运行 `pnpm check`、OpenSpec 严格校验和适用的前端构建检查，确认失败项已关闭并记录命令、基线、环境和结果，提交该任务独立 Git commit。

## Workflow follow-up

- 代码实现完成并通过项目门禁后，按仓库规则确认每个任务都有独立 Git commit。
- 变更实现完成后运行 `$openspec-archive-change` 归档本变更，并保留迁移和验证证据。
