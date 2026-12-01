# Proposal

## Why

SaaSForge 用户端使用 `/{locale}/...`，后台使用 `/admin/{locale}/...`，两套 locale 位置导致 Proxy、路径解析、语言切换、布局和认证回跳存在重复逻辑。`next-intl` 的统一 routing 需要 locale 位于路径首段，后台当前路径无法直接复用同一套路由配置。

现在统一 locale 前缀，可以让用户端、公开站点和后台共享一套路由、导航、Provider 和首屏语言解析，同时保留 Admin Host、API 路径、会话和权限事实。

## What Changes

- **BREAKING** 将后台 canonical URL 从 `/admin/{locale}/...` 改为 `/{locale}/admin/...`。
- 将后台 route tree 从 `app/admin/[locale]/...` 移动到 `app/[locale]/(admin)/admin/...`。
- 将用户端、公开站点和后台统一纳入首段 locale 路由，首版支持 `zh-CN` 和 `en-US`。
- 将旧 `/admin/{locale}/...`、无 locale `/admin/...` 和后台 Host 根入口通过安全 308 跳转到新的 canonical URL。
- 调整 User Host 和 Admin Host 的路径边界，拒绝跨 surface 访问和非法 locale。
- 让 `next-intl` routing middleware、navigation、locale Provider 和首屏 `html lang` 覆盖统一 locale 路由。
- 将用户端布局和后台布局拆分，避免 Admin 页面继承用户 session、workspace Provider 或用户端导航。
- 更新 Admin 语言切换、登录、激活、验证、重置密码、`returnTo`、邮件链接和 OAuth 回调路径。
- 更新后台 metadata、canonical、noindex、page-plan、缓存 revalidation 和路由测试。
- 保持 `/api/v1/admin/**`、Admin session Cookie、CSRF、MFA、step-up、权限、审计和 API audience 不变。

## Capabilities

### New Capabilities

- `internationalization/unified-locale-routing`: 用户端、公开站点和后台统一 locale 前缀、Host 边界、旧 URL 迁移、语言导航和认证回跳行为。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立新的统一 locale 路由能力规范。

## Impact

- 影响 `apps/web/app/**` 路由树、`proxy.ts`、`lib/surface.ts`、`lib/admin-locale.ts`、用户和后台 Layout、导航、认证回跳及页面测试。
- 影响所有 Admin 页面 URL、邮件中的 Admin 链接、OAuth redirect URI、canonical 和缓存路径。
- 需要更新 page-plan 和相关 OpenSpec 追溯关系。
- 不修改后端 API 路径、数据库、会话 Cookie、权限模型或 Admin Host 配置。
- 迁移期间需要同时验证旧 Admin URL 的 308 兼容行为和新 canonical URL 的真实登录流程。
