# Design

## Context

当前用户端位于 `apps/web/app/[locale]`，后台位于 `apps/web/app/admin/[locale]`，另有无 locale 的 `app/admin/**` 兼容入口。`apps/web/lib/surface.ts` 根据 Host 和 pathname 区分 User、Admin 与 API，`apps/web/lib/admin-locale.ts` 生成 `/admin/{locale}/...` URL 并处理 legacy redirect。用户端 locale、Admin locale、认证回跳和首屏语言声明由多处辅助逻辑共同维护。

本变更把后台 URL 迁移到 `/{locale}/admin/...`，需要同时调整 Next.js route tree、Host 判定、Proxy、布局、认证链接、metadata、缓存和测试。目标是让 locale 位置统一，同时保留 Admin Host、API 路径、session、权限和 CSRF 边界。

## Goals / Non-Goals

**Goals:**

- 让公开页面、用户端和后台共享首段 locale URL 结构。
- 为 `next-intl` routing 和 navigation 提供单一 locale 路径事实。
- 通过 308 安全迁移旧 Admin URL，并规范化认证回跳。
- 拆分用户与后台 layout，保持 session、权限、导航和 Provider 隔离。
- 更新后台 metadata、noindex、canonical、缓存和真实登录流程。

**Non-Goals:**

- 不改变 User API、Admin API、数据库、session Cookie 或权限模型。
- 不把 locale 加入 `/api/v1/**` 或 `/api/v1/admin/**`。
- 不改变 Admin Host 和 User Host 的部署域名。
- 不在本变更中增加语言偏好持久化、Cookie 或邮件模板本地化。
- 不保留旧 Admin 页面作为可渲染的第二 canonical 入口。

## Decisions

### Locale-first route topology

将现有 Admin route groups 移动到 `app/[locale]/(admin)/admin`。用户端固定在 `app/[locale]/(user)`，公开页面放在 `app/[locale]/(public)`，route group 不进入 URL。

`app/[locale]/layout.tsx` 只保留 locale 校验、公共 metadata、HTML `lang` 和共享翻译 Provider。用户 session、workspace Provider、用户 Header 和用户导航移动到 `(user)/layout.tsx`。Admin session、权限边界、noindex、AdminShell 和 Admin Provider 放入 `(admin)/admin/layout.tsx`。

这样可以使用单一首段 locale，同时避免把 Admin 页面放入用户 session 或 workspace 上下文。保留两个独立根 layout 会让 `next-intl` routing 出现重复 locale 事实，因此不采用双根路径并行方案。

### One next-intl routing configuration

`next-intl` routing 固定：

```ts
locales: ["zh-CN", "en-US"]
defaultLocale: "zh-CN"
localePrefix: "always"
localeDetection: false
```

locale 由 pathname 首段决定。Accept-Language、Cookie 和隐式默认语言不会覆盖显式路径。普通 User 与 Admin navigation 都从同一 routing 配置生成。

保留现有 `userAppPath` 和资源路径辅助函数的业务参数能力。Admin 路径辅助函数改为生成 `/${locale}/admin`，不再维护第二段 locale 解析。

### Proxy ordering and surface checks

Proxy 处理顺序固定为：

1. 解析 Host 和请求路径。
2. 识别 API、静态资源和健康检查绕过。
3. 将旧 `/admin/{locale}/...` 和无 locale `/admin/...` 规范化为 `/{locale}/admin/...`。
4. 校验 User Host 与 Admin Host 的 locale-first surface 边界。
5. 对页面请求调用 `next-intl` middleware。
6. 注入可信 locale 请求头和 CSP nonce。

旧 Admin 路径必须在 `next-intl` middleware 前处理，避免缺少首段 locale 的旧路径被错误解释为默认 locale 页面。API 请求不参与页面 locale 重定向。

### Legacy redirect and query normalization

旧路径统一返回 308：

```text
/admin/zh-CN/users → /zh-CN/admin/users
/admin/en-US/login → /en-US/admin/login
/admin            → /zh-CN/admin
```

查询参数沿用现有 `adminLocalePath` 的安全策略。token、筛选参数和同源安全 `returnTo` 可以保留。`returnTo` 中的旧 `/admin/{locale}` 前缀转换为 `/{locale}/admin`，外部 origin、协议相对路径和未允许的认证参数丢弃。

重定向完成稳定运行周期并确认外部链接已更新后，删除旧 route tree。旧路径不保留独立页面渲染和独立缓存。

### Host and API boundaries

Admin Host 允许：

```text
/{locale}/admin/...
/api/v1/admin/...
```

User Host 允许公开和用户端 `/{locale}/...`，拒绝 `/{locale}/admin/...`。Admin Host 对用户页面路径执行拒绝或既有 surface 处理。API surface 保持现有 Host 规则和路径，不增加 locale。

### Authentication and external links

AdminAuthPage、AdminBoundary、激活、验证邮箱和重置密码页面统一生成 `/{locale}/admin/...`。邮件中的 Admin 链接在 canonical 路由启用后更新为 locale-first 地址，旧邮件中的路径仍可通过 308 进入新页面。

OAuth redirect URI、回调白名单和 Playwright fixture 必须与新路径同步。一次性 `code`、`state`、token 和 sessionStorage 状态不复制到未经 allowlist 的语言切换目标。

### Metadata, canonical and revalidation

Admin metadata 使用 `/{locale}/admin/...` canonical，并继续 noindex。公开 sitemap、robots 和 `llms.txt` 不收录 Admin。页面 revalidation 只使用新路径，旧路径仅执行 308。

### Alternatives considered

- 保留 `/admin/{locale}` 并只在消息层使用 `next-intl`。迁移风险更低，但无法让后台复用同一首段 locale routing 和 navigation。
- 将后台迁移到 `/{locale}/admin`，同时保留两套路由长期渲染。兼容性较高，但会形成重复 canonical、重复缓存和重复权限入口。
- 使用独立 Admin middleware。可以保持当前目录结构，但会继续维护两套 locale 解析和切换逻辑，与统一 routing 目标冲突。

## Risks / Trade-offs

- [Risk] 后台 canonical URL 发生变化 → [Mitigation] 旧路径统一 308，保留查询参数 allowlist，更新邮件、OAuth、page-plan 和真实登录验收。
- [Risk] 用户端 `[locale]` layout 把用户 Provider 传给后台 → [Mitigation] 将用户 session 和 Admin session 分别放入 route group layout，并增加上下文隔离测试。
- [Risk] Proxy 先运行 `next-intl` 导致旧 Admin 路径错误重定向 → [Mitigation] 旧路径规范化和 Host 判断放在 `next-intl` middleware 之前。
- [Risk] 认证回跳重复 locale 或回到旧路径 → [Mitigation] 所有 `returnTo` 经过统一解析、规范化和同源校验，并增加 token、state、筛选参数回归测试。
- [Risk] 旧路径缓存和新路径缓存同时存在 → [Mitigation] 旧页面只返回 308，canonical 和 revalidation 只使用新路径，发布后清理旧缓存。
- [Risk] route tree 移动遗漏 Admin 页面 → [Mitigation] 根据现有 `app/admin/[locale]` 文件清单逐页迁移，并在页面 smoke 中覆盖 auth、console、列表和详情路由。
- [Risk] OAuth provider 或邮件链接仍使用旧 redirect URI → [Mitigation] 在部署前更新白名单和模板，并用真实登录和一次性 token 流程验收。

## Migration Plan

1. 盘点 `app/admin/**`、`adminLocalePath`、Admin metadata、认证回跳、邮件链接和测试 fixture，建立迁移清单。
2. 先编写 locale-first 路由、旧路径 308、Host 边界、`returnTo` 规范化和上下文隔离的失败测试。
3. 创建新的 `[locale]` route groups，拆分公共、用户和后台 layout，确保旧页面仍可通过兼容入口访问。
4. 更新 Proxy、surface 判断和 URL 辅助函数，使新路径成为 Admin canonical。
5. 更新 Admin navigation、认证流程、语言切换、metadata、邮件链接、OAuth 白名单和 revalidation 路径。
6. 通过 308 将旧路径导向新路径，运行用户端、后台、API、认证和 SEO smoke 验证。
7. 更新所有内部链接和外部配置后，删除旧 Admin route tree 和重复 locale 解析。
8. 在稳定基线上运行 `pnpm check`、真实登录验收和 OpenSpec 严格校验。

回滚时恢复旧 Admin route tree、旧 canonical 生成和旧内部链接，保留新路径到旧路径的临时 308 兼容窗口。User API、Admin API、数据库和 session 不需要回滚。

## Open Questions

无。目标 URL、迁移方式、Host 边界、布局拆分和旧路径兼容已经确定。
