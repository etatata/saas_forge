# Proposal

## Why

SaaSForge 当前用户端已经有 `zh-CN` 与 `en-US` 的 locale 路由，但界面文案仍分散在组件、公共消息、站点配置和 Admin typed catalog 中。Server Component、Client Component、日期数字格式化和错误码展示缺少统一入口，导致英文页面出现中文残留且迁移规则难以复用。

现在引入 `next-intl`，可以在保留现有用户端 URL、Admin URL、Host 路由、认证参数和 CSP 边界的前提下，统一 Web 端消息加载、翻译调用与区域格式化。

## What Changes

- 在 `apps/web` 引入 `next-intl`，建立请求级 locale 配置、消息目录和用户端导航封装。
- 将用户端和公开站点的固定界面文案迁移到 `zh-CN` 与 `en-US` 消息目录。
- 补齐 `/[locale]/app/account` 个人账号页面的双语文案，并启用复用现有 locale 下拉组件的页面语言切换。
- 为 Server Component 和 Client Component 提供统一翻译入口，并统一日期、时间、数字、货币和复数格式化。
- 保留用户端 `/[locale]` URL，使用 `localePrefix: "always"`，默认 locale 继续为 `zh-CN`。
- 将 `next-intl` middleware 与现有 Host 路由、CSP 和 locale 请求头处理组合，关闭新的 Accept-Language 与 Cookie 自动跳转行为。
- 保留用户端认证参数、`returnTo`、workspace 深链接和 OAuth 回调的现有安全过滤逻辑。
- 将 Admin 固定消息逐步迁移到相同消息运行时，同时保留 `/admin/{locale}/...` URL 和后台独立的 locale 路径辅助函数。
- 保留 `site-config.ts` 中的结构化本地化配置、CMS 内容本地化字段、后端错误码和用户生成内容的数据边界。
- 账户页语言切换由 URL locale 驱动，切换保留当前账号会话、页面路径、允许的查询参数和安全回跳；本变更不把 `en-US` 写入用户 profile 的 `uiLocale` 偏好。
- 删除迁移完成后不再使用的用户端公共消息、Admin catalog、重复 Provider 和重复 locale 解析入口。

## Capabilities

### New Capabilities

- `internationalization/locale-messages`: 统一 Web 端 locale 消息加载、Server/Client 翻译、区域格式化、路由兼容和消息迁移边界。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立新的 Web locale 消息能力规范。

## Impact

- 影响 `apps/web/i18n/**`、`apps/web/messages/**`、`apps/web/proxy.ts`、用户端 locale layout、公开页面、`components/account/personal-account.tsx`、用户控制台和后台消息 Provider。
- 增加 `next-intl` 前端依赖，不修改 User API、Admin API、Worker、数据库、会话 Cookie 或 API URL。用户 profile 的 `uiLocale` 仍由现有后端契约限制为 `zh-CN`。
- 影响用户端和后台组件的文案调用方式、测试 Provider、locale 导航和格式化工具。
- 需要验证现有 `/zh-CN/**`、`/en-US/**`、`/admin/zh-CN/**` 和 `/admin/en-US/**` 地址、认证回跳、SEO metadata、CSP 和 Host 路由保持可用。
