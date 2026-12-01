# locale-first Admin 路由迁移清单

## 当前 route tree

- 旧后台页面位于 `apps/web/app/admin/[locale]/`，包含 `(auth)`、`(console)`、`layout.tsx` 和 `apps/web/app/admin/layout.tsx` 兼容入口。
- 用户和公开页面位于 `apps/web/app/[locale]/`，当前公共 layout 同时包裹用户默认空间上下文和公开导航。
- 无 locale 的 `apps/web/app/admin/(auth)` 与 `apps/web/app/admin/(console)` 页面仍作为旧入口存在。

## 代码引用范围

```text
apps/web/lib/admin-locale.ts
apps/web/lib/admin-metadata.ts
apps/web/lib/surface.ts
apps/web/proxy.ts
apps/web/components/admin/admin-shell.tsx
apps/web/components/admin/admin-language-switcher.tsx
apps/web/components/admin/admin-boundary.tsx
apps/web/components/auth/auth-panel.tsx
apps/web/app/admin/**
apps/web/test/admin-*.test.ts
apps/web/test/surface.test.ts
apps/web/test/locale-*.test.ts
```

`rg` 盘点确认后台路径主要通过 `adminLocalePath`、`localizedAdminHref`、`adminSwitchPath` 和 `adminPageMetadata` 生成。认证回跳集中在 Admin AuthPanel、Admin Boundary 和 `admin-locale.ts`。API client 继续使用 `/api/v1/admin/**`，不参与页面 locale 重定向。

## 迁移边界

- 新 canonical 页面路径使用 `/{locale}/admin/...`。
- 旧 `/admin/{locale}/...`、无 locale `/admin/...` 和 Admin Host 根入口由 Proxy 返回 308。
- User Host 拒绝 `/{locale}/admin/**`，Admin Host 保留 `/api/v1/admin/**` 和共享静态资源访问。
- Admin session、CSRF、MFA、step-up、权限、审计和 API URL 不改变。
- metadata、canonical、语言切换、认证 `returnTo`、邮件链接和 OAuth callback 需要同步更新。
