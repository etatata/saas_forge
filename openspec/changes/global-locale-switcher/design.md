# Design

## Context

本变更的动机和行为范围见 `proposal.md`，可观察要求见 `specs/internationalization/locale-switching/spec.md`。

当前 `apps/web/app/[locale]/layout.tsx` 是服务端布局，只接收 locale 参数。它包裹公开页面、认证页面和 `/[locale]/app/**` 用户控制台，但无法读取当前 pathname 和 searchParams。认证流程使用查询参数承载邀请 token、邮箱操作 token 和安全的 `returnTo`，OAuth 回调还依赖一次性 `code`、`state` 以及 sessionStorage 状态。`apps/web/app/layout.tsx` 当前把 HTML `lang` 固定为 `zh-CN`，`apps/web/proxy.ts` 已经负责转发请求头和 CSP nonce。

## Goals / Non-Goals

**Goals:**

- 在一个共享用户端布局中覆盖所有 `/{locale}` 用户页面。
- 保留动态路径、可用查询参数和认证返回上下文。
- 让切换器在服务端布局中保持轻量，并满足键盘和屏幕阅读器访问要求。
- 让初始 HTML 的 `lang` 与请求 locale 一致。
- 保持现有用户会话、权限校验和 OAuth provider 接口不变。

**Non-Goals:**

- 不为 `/admin/**` 增加 locale 路由或后台语言切换。
- 不增加用户或 workspace 的语言偏好字段、Cookie 或持久化设置。
- 不在本变更中补齐现有页面的全部英文文案。
- 不复制 OAuth 回调中的一次性参数到目标语言 URL。

## Decisions

### Shared server layout with a client leaf

在 `app/[locale]/layout.tsx` 中保留服务端布局，只引入一个小型客户端 `LocaleSwitcher`。组件接收服务端已解析的当前 locale 和已启用 locale 集合，使用 `usePathname()` 替换 URL 首段，使用 `useSearchParams()`读取当前查询参数，再为每个目标语言生成同路径链接。

布局用 `Suspense` 包裹组件，并提供只显示当前语言的稳定 fallback。这样切换器可以读取浏览器导航上下文，同时避免把整个 layout 和页面内容推入客户端渲染。

每个页面分别传递 pathname 和 searchParams 的方案能够获得更精确的服务端查询参数控制，但会重复修改所有页面入口。把整个 locale layout 改为客户端组件会扩大 hydration 范围，且没有必要。共享服务端布局和客户端叶子组件保留了当前页面边界。

### Pure URL transformation

新增纯 URL 辅助逻辑，输入当前 pathname、当前 locale、目标 locale 和 URLSearchParams，输出相对路径。逻辑只替换第一个 locale 段，因此会保留动态 slug、workspace ID、嵌套资源路径和已编码路径段。

普通用户页面保留重复查询参数和筛选参数。认证页面只复制允许的 token 与安全 returnTo 参数。`returnTo` 通过现有内部路径规则校验，并把已知的 `/zh-CN` 或 `/en-US` 前缀改写为目标 locale。未知参数不会进入认证切换链接。

OAuth callback 路由使用一次性 provider 参数和 sessionStorage 状态。该路径不渲染可离开的语言切换入口，避免用户在回调尚未完成时改变 redirect URI 或复制敏感查询参数。

### Enabled locale source and accessibility

切换器的选项读取 `resolveSiteConfig().locales`，并用 `supportedLocales` 做类型和路径校验。站点只启用一种语言时不显示替代语言入口。语言选项使用 `next/link`，通过现有 `buttonVariants` 或等价语义 token 赋予按钮视觉，当前语言设置 `aria-current="page"`，语言组提供本地化 `aria-label`。

使用真实链接保留了导航语义、键盘操作和新标签页行为。使用原生 button 再调用 router 会把页面导航错误表达为动作，并增加客户端状态处理。

### Server-side document language

`proxy.ts` 根据请求 pathname 的第一个受支持 locale 段生成可信的 `x-locale` 请求头。根布局读取该头并设置 `<html lang>`，没有 locale 的路由使用 `zh-CN` 默认值。该方式让英文页面的初始 HTML 在 hydration 前就声明 `en-US`，也避免通过客户端 effect 延迟修正文档语言。

proxy 只从 pathname 生成该值，不信任客户端传入的同名请求头。`/admin/**` 和 API 路由继续使用默认语言处理。

## Risks / Trade-offs

- [Risk] 客户端切换器在首次 hydration 前只能展示 fallback → 使用固定尺寸的当前语言 fallback，避免 Header 内容跳动。
- [Risk] 任意复制查询参数可能把一次性或敏感参数带到新 URL → 认证路由使用参数 allowlist，OAuth callback 完全隐藏切换入口。
- [Risk] 站点配置启用语言集合与静态 supportedLocales 不一致 → 切换器只展示已启用集合，目标 URL 仍经过受支持 locale 校验，并补充单测覆盖单语言配置。
- [Risk] 现有 reset、verify、join 和用户控制台仍有中文固定文案 → 本变更只验收路由切换和现有资源选择，文案补齐另行追踪。
- [Risk] 受保护页面切换后重新挂载用户树 → 复用现有 session Cookie、UserBoundary 和目标 locale 的 requireUserSession，切换不会改变会话或 workspace 权限事实。

## Migration Plan

1. 先为纯 URL 辅助逻辑、查询参数策略、启用语言集合和 OAuth callback 边界补充失败测试。
2. 实现客户端切换器，并在 locale layout 的 Header 接入 `Suspense`。
3. 更新 proxy 和根布局，使服务端 HTML `lang` 使用请求 locale。
4. 增加公开页、认证页、用户控制台和工作空间路径的两种 locale smoke 验证。
5. 完成聚焦检查和完整工程门禁后，按仓库规则为实施任务分别创建 Git commit。

回滚时移除 Header 中的切换器、locale 请求头读取和对应纯辅助逻辑，保留现有 locale URL、会话和认证实现。
