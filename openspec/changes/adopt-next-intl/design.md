# Design

## Context

当前用户端位于 `apps/web/app/[locale]`，后台位于 `apps/web/app/admin/[locale]`。`apps/web/proxy.ts` 同时负责 Host 路由、CSP nonce 和 locale 请求头，`apps/web/lib/i18n.ts` 解析 `zh-CN` 与 `en-US`，`locale-auth.ts` 负责认证参数和 `returnTo` 安全处理。用户端仍有组件硬编码文案，`/app/account` 的主体内容仍固定为中文且语言按钮禁用，后台使用独立的 typed message catalog。

本变更需要引入新的 Web 依赖，同时兼容 Next.js 16 App Router、Server Component、Client Component、现有 locale URL、Admin session、认证回跳和后台独立 Host。

## Goals / Non-Goals

**Goals:**

- 让 `next-intl` 成为 Web 固定界面文案和区域格式化的统一运行时。
- 保持用户端 `/{locale}/...` 和后台 `/admin/{locale}/...` 的现有 URL。
- 保留 Host 路由、CSP、Admin session、CSRF、MFA、step-up 和 API audience 边界。
- 为 Server Component、Client Component、metadata 和错误码提供统一 locale 消费入口。
- 让两种 locale 的 namespace 和 message key 在测试或构建阶段可校验。
- 允许用户端、公开站点和后台按阶段迁移，降低一次性替换风险。
- 让 `/[locale]/app/account` 在两种 locale 下显示完整固定文案，并通过既有 locale 下拉组件切换当前页面语言。

**Non-Goals:**

- 不把后台 URL 改为 `/{locale}/admin/...`。
- 不增加用户或 workspace 的语言偏好字段、Cookie 或新的 API。
- 不把账户页的 URL 切换写入现有 profile `uiLocale` 字段。跨会话语言偏好需要另一个变更扩展 User API 契约。
- 不把 CMS 正文、用户输入、AI 输出或结构化站点配置复制到静态消息目录。
- 不在本变更中引入翻译管理平台、在线编辑器或自动翻译服务。
- 不修改 User API、Admin API、Worker、数据库 schema、邮件 outbox 或邮件模板数据模型。

## Decisions

### Use next-intl as the Web message runtime

使用 `next-intl` 提供请求级消息加载、Server/Client Component 翻译、ICU 插值和区域格式化。依赖版本必须在当前 Next.js 16.4.5、React 19.3.1 和锁文件条件下验证后固定。

选择 `next-intl` 是因为它能覆盖本变更的消息、格式化和导航边界，并能先接入消息层，再逐步接管用户端 locale routing。保留当前自研方案会继续承担 Provider、复数、格式化和 key 检查的维护成本。`next-international` 虽然更轻量，但其 middleware 和 locale 切换行为与现有 Proxy、认证参数过滤存在更大重叠。

### Keep locale prefix and disable implicit detection

用户端 routing 配置固定 `locales: ["zh-CN", "en-US"]`、`defaultLocale: "zh-CN"`、`localePrefix: "always"` 和 `localeDetection: false`。URL 中的 locale 是页面语言的首要事实，未启用 locale 由现有入口处理，不能因为浏览器 Accept-Language 或新 Cookie 改变现有深链接行为。

`/zh-CN/...` 和 `/en-US/...` 继续作为用户端 canonical URL。Admin 的 `/admin/{locale}/...` 不纳入该 routing 配置的路径重写范围。

### Compose routing with the existing proxy

现有 `proxy.ts` 先完成 Host 和 Surface 决策、拒绝或业务重定向、API 和静态资源绕过，再对用户端文档请求调用 `next-intl` middleware。响应最后统一附加 CSP。后台页面只使用现有 pathname locale 解析和请求头注入。

Proxy 只信任从 pathname 解析出的 locale。客户端传入的同名请求头不能覆盖它。现有 `x-saasforge-locale` 在根 layout 和后台初始 HTML 的 `lang` 迁移完成前继续保留。

### Request configuration and Provider boundary

增加 `apps/web/i18n/request.ts`，通过固定 locale loader 加载 `messages/zh-CN.json` 或 `messages/en-US.json`。用户端 `[locale]` layout 放置 `NextIntlClientProvider`，只向当前用户树传递所需消息。

Server Component 使用 `getTranslations` 和 `getFormatter`。Client Component 使用 `useTranslations` 和 `useFormatter`。API client、transport、领域用例和通用数据层只保留稳定错误 code、枚举 ID 和原始事实，由页面边界翻译展示。

后台 `[locale]` layout 在过渡期继续提供兼容 Provider，将现有 `AdminMessages` 映射到 `admin` namespace。后台页面迁移完成后删除旧 Provider 和 catalog，但保留后台 URL 辅助函数。

### Message catalog ownership

固定界面文案进入：

```text
apps/web/messages/zh-CN.json
apps/web/messages/en-US.json
```

namespace 按 `common`、`public`、`auth`、`userConsole`、`workspace`、`billing`、`notifications`、`errors`、`admin` 和 `metadata` 划分。消息 key 采用稳定语义 ID，不把中文或英文句子作为 key。

`site-config.ts` 继续维护产品名称、套餐、能力和 SEO 等结构化本地化字段。CMS 内容继续由 content 模块按语言存储，API 错误继续返回稳定 code，用户输入和 AI 输出继续保存原文。

### Preserve navigation and authentication safety

用户端普通链接逐步迁移到 `i18n/navigation.ts` 导出的 locale-aware `Link`、`redirect`、`useRouter` 和 `usePathname`。现有 `localeSwitchPath` 先作为安全适配层保留，继续处理认证 token、筛选参数、OAuth callback 排除规则和内部 `returnTo` 前缀转换。

后台继续使用 `adminLocalePath`、`localizedAdminHref` 和 `adminSwitchPath`。这些工具负责 `/admin/{locale}` 路径拓扑和后台认证回跳，不能由用户端 navigation API 直接替代。

### Enable the account page locale switch

`apps/web/components/account/personal-account.tsx` 使用 `userConsole` namespace 渲染标题、资料表单、头像提示、安全操作、异步反馈、错误 code 和辅助文本。页面通过现有 `LocaleSwitcher` 与 `LanguageDropdown` 提供语言下拉，切换目标由当前 pathname 和 `localeSwitchPath` 计算，保留 `/[locale]/app/account` 路径、允许的查询参数和同源 `returnTo`。

语言切换只改变当前 URL locale，不调用 profile PATCH，也不改变会话、昵称、头像或后端 `uiLocale`。`PersonalAccount` 继续把 profile 保存请求发送为当前后端契约允许的 `zh-CN`。需要跨会话保存英文偏好的需求必须单独修改 OpenAPI、生成类型、Go 校验和 profile 测试。

### Validate catalog completeness

为消息目录建立静态结构检查，验证 `zh-CN` 和 `en-US` 的必需 namespace、key 集合和参数占位符一致。测试必须在两种 locale 下渲染代表性的用户端、公开站点和后台页面，并把缺失 key 作为可定位失败。

### Alternatives considered

- 继续使用当前自研方案。它可以保持依赖最少，但需要继续维护 Server/Client Provider、格式化、复数和消息完整性工具，无法解决当前文案分散问题。
- 使用 `next-international`。它的类型推导和运行时较轻，但需要重新整合 middleware、查询参数保留和认证路径，格式化边界仍需项目自建。
- 把后台迁移到 `/{locale}/admin`。它可以使用一套标准 routing，但会改变已发布后台 URL、legacy redirect、page-plan 和后台回跳，因此本变更保留现有后台路径。
- 只使用 Next.js 官方字典。它适合小型页面，但缺少统一 Client API、格式化入口和成熟的导航抽象。

## Risks / Trade-offs

- [Risk] `next-intl` middleware 与 Host/CSP proxy 组合后改变重定向顺序 → [Mitigation] 固定 Proxy 顺序，增加用户端、后台、API、静态资源和 Host smoke 测试。
- [Risk] Admin 路径的 locale 位于第二段，导致统一 routing 误处理 → [Mitigation] routing 只覆盖用户端，后台继续使用现有路径解析和消息 Provider 适配层。
- [Risk] Provider 传递全部消息增加 Client payload → [Mitigation] 按用户端和后台边界加载当前 catalog，迁移后按 namespace 检查传输体积。
- [Risk] locale 切换复制敏感查询参数 → [Mitigation] 保留现有 allowlist、`returnTo` 校验和 OAuth callback 隐藏入口，并增加回归测试。
- [Risk] 旧消息 catalog 与新 JSON 重复维护 → [Mitigation] 先建立迁移清单和 key 完整性检查，按页面域迁移，完成后删除旧入口。
- [Risk] `next-intl` 版本与 Next.js 16.4.5 不兼容 → [Mitigation] 先在隔离分支安装并运行类型检查、构建、Server/Client 渲染测试和 `pnpm check`，验证通过后锁定版本。
- [Risk] 缺失英文文案在迁移期间继续进入页面 → [Mitigation] 为迁移页面增加两种 locale 的渲染测试，并在完成阶段执行硬编码文案盘点。

## Migration Plan

1. 盘点用户端、公开站点和 Admin 的固定文案、现有消息入口、格式化调用和页面测试。
2. 安装并锁定兼容版本，创建 request config、routing、navigation、消息目录和 Provider 测试工具。
3. 组合用户端 next-intl middleware 与现有 Proxy，保持 `always` 前缀、关闭隐式检测，并验证旧 URL、Host、CSP 和 API 绕过。
4. 迁移用户端共享 layout、Header、Sidebar、认证、workspace、billing、notification 和 account 页面。账户页补齐 `userConsole.account` 双语消息，并接入 URL 驱动的语言下拉。
5. 迁移公开站点固定文案和 metadata，保留 site-config 与 CMS locale 字段。
6. 为 Admin 增加兼容 Provider，按 auth、shell、navigation、console-kit 和业务域迁移 catalog 与组件。
7. 运行两种 locale 的组件、路由、认证回跳、格式化、Admin 深链接和页面 smoke 测试。
8. 删除已无引用的旧 messages、Admin catalog、重复 Provider 和重复 locale 读取入口。
9. 在稳定基线上运行 `pnpm check`、OpenSpec 严格校验和真实登录页面验收。

回滚时先恢复旧消息入口和 Provider，再关闭用户端 next-intl middleware。URL、Admin session、API 路径和数据库不需要回滚。

## Open Questions

无。`localePrefix: "always"`、关闭隐式 locale 检测、保留 `/admin/{locale}` 和分阶段迁移已经作为本变更的设计决定。
