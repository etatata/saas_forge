# Design

## Context

本变更的动机和范围见 `proposal.md`，可观察要求见 `specs/internationalization/default-locale/spec.md`。

当前默认 locale 分散在 next-intl routing、请求消息配置、`apps/web/lib/i18n.ts`、用户认证回跳、Admin locale 辅助函数、公开站点设计配置和 API client 默认参数中。用户端 URL 使用 `localePrefix: "always"` 且 `localeDetection: false`，因此默认语言只负责无 locale 或非法 locale 的受控回退。Admin 使用独立的 `/admin` surface 和 `adminDefaultLocale`。

用户 profile 的 `uiLocale` 仍由 identity 契约限定为 `zh-CN`，通知、邮件和内容数据有自己的语言字段和 fallback。它们不属于本变更的默认 Web 入口范围。

## Goals / Non-Goals

**Goals:**

- 让用户端和 Admin 的无 locale 入口统一落到 `en-US`。
- 让 URL 解析、消息加载、文档 `lang`、认证回跳和公开站点设计读取共享同一个默认 locale。
- 保留显式 `/zh-CN/**`、`/en-US/**`、安全 `returnTo`、Host 边界和 locale 切换。
- 让 OpenAPI 源契约、生成客户端和测试反映公开站点设计的英文默认值。
- 提供无数据库迁移的回滚路径。

**Non-Goals:**

- 不启用浏览器 `Accept-Language` 或 Cookie 自动检测。
- 不修改 profile `uiLocale` 的 OpenAPI、Go 校验、数据库记录或历史用户数据。
- 不改变邮件、通知、CMS 正文、AI 输出和用户输入的语言事实。
- 不改变已带 locale 的 canonical URL，不删除中文消息目录。

## Decisions

### Centralize the default locale

新增一个 Web locale 配置入口，导出 `supportedLocales`、`defaultLocale` 和类型。`i18n/routing.ts`、`i18n/request.ts`、`lib/i18n.ts`、`lib/site-config.ts`、`lib/site-design.ts`、`lib/locale-auth.ts` 和 `lib/admin-locale.ts` 读取同一个默认值，避免在各文件维护独立的 `"zh-CN"` fallback。

使用单一配置源可以保证路由重定向、消息目录、HTML `lang`、站点配置和认证回跳一致。仅修改 `routing.defaultLocale` 会留下多个中文 fallback，导致入口地址和页面语言不一致。

### Keep URL locale authoritative

保留 `locales: ["zh-CN", "en-US"]`、`localePrefix: "always"` 和 `localeDetection: false`。next-intl 负责用户端无 locale 入口的默认重定向，现有 Proxy 继续负责 Host、API、静态资源和 Admin surface 边界。显式 locale 通过 pathname 解析，不接受浏览器语言偏好覆盖。

不采用 Accept-Language 自动检测，因为同一无 locale URL 会根据请求环境返回不同内容，增加缓存、SEO、测试和认证回跳的不确定性。

### Align Admin default and legacy redirects

`adminDefaultLocale` 改为共享的 `en-US` 默认值。Admin Host 根路径、无 locale 的旧 Admin 路径和缺失 locale 的 Admin 登录回跳都通过现有 `adminLocalePath`、`legacyAdminPath` 和 `routeRequest` 生成英文路径。

显式 `/zh-CN/admin/...` 和 `/en-US/admin/...` 保留原语言。`returnTo` 继续通过 Admin allowlist 和同源路径校验，不复制外部地址或未允许参数。

### Align user authentication fallbacks

用户端 `legacyLocalePath`、`SessionBoundary`、`userConsoleLoginPath` 和相关认证辅助函数使用共享默认 locale。失效会话仍保留当前显式 locale，只有路径无法解析 locale 时才使用 `en-US`。安全 `returnTo` 继续保留其原有 locale 前缀转换和参数过滤规则。

### Align public site defaults

`defaultSiteConfig`、站点设计解析器、landing template locale 解析和 `readPublicSiteDesign` 的缺省值统一到 `en-US`。公开站点 URL 中的显式 locale 仍选择对应的标题、描述、计划和模板数据。

User API 的 `GET /api/v1/site-design` 在省略或收到非法 locale 时按同一规则处理。OpenAPI 源文件修改后运行 `pnpm contracts:generate`，生成的 bundle 和类型只作为产物验证，不手工编辑。

### Keep profile and content language boundaries

默认入口切换只改变 UI 路由和缺省读取。profile `uiLocale` 继续遵守现有 `zh-CN` contract，通知和邮件继续使用写入 outbox 的 locale，CMS 内容和用户生成内容继续按业务数据语言处理。这样可以避免把 UI 默认值误作为用户偏好或内容翻译策略。

### Verification strategy

先覆盖纯 locale 解析和路径辅助函数，再覆盖消息请求配置、Proxy/Admin surface、公开站点 API、会话回跳和 HTML `lang`。真实浏览器场景覆盖用户 Host、Admin Host、无 locale、非法 locale、显式中文和显式英文路径，并核对 query 参数和返回地址。

## Risks / Trade-offs

- [Risk] 只修改 next-intl routing 会留下中文 fallback → Mitigation 由共享默认配置统一驱动所有 Web 与 API client 辅助函数。
- [Risk] Admin 根入口和用户端入口使用不同默认值 → Mitigation Admin `adminDefaultLocale` 直接引用共享英文默认值，并覆盖 Host 根路径测试。
- [Risk] 公开站点设计请求与页面 locale 不一致 → Mitigation 页面解析器、API client 默认参数和 User API 缺省 query 使用同一默认值。
- [Risk] 旧认证回跳丢失 token 或 returnTo → Mitigation 保留现有 allowlist、同源校验和参数回归测试。
- [Risk] 默认英文被误写入 profile 或通知 → Mitigation 将 profile、通知和内容边界列为显式 Non-Goals，并保留现有 schema 与 Go 校验。
- [Risk] URL 默认值改变导致缓存和 SEO 入口变化 → Mitigation 保留显式 locale canonical，验证 `/`、无 locale 认证入口、metadata、hreflang 和 sitemap。

## Migration Plan

1. 先增加共享默认 locale 配置和失败测试，固定当前显式 locale、非法 locale、认证回跳和 Admin legacy 行为。
2. 修改 Web routing、消息 loader、通用 locale 解析、用户认证回跳和 Admin 默认入口。
3. 修改公开站点配置、site-design client/API 默认参数和 OpenAPI 源契约，运行契约生成与新鲜度检查。
4. 更新用户端、Admin、公开站点、会话边界、metadata 和 Host 根路径测试。
5. 从真实用户 Host 和 Admin Host 进入无 locale、显式中文和显式英文路径，记录重定向、HTML `lang`、消息目录、query 参数和返回路径。
6. 在聚焦检查通过后运行 `pnpm check`。若需要回滚，恢复共享默认值为 `zh-CN` 和相应生成契约，不需要数据库迁移。

## Open Questions

无。首期范围采用统一 Web/Admin 英文默认入口，保持 URL locale 确定性，并保留 profile、邮件和通知语言契约。
