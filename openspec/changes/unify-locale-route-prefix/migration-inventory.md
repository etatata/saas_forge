# locale-first Admin 路由迁移清单

## 当前 route tree

- 后台页面已迁移到 `apps/web/app/[locale]/(admin)/admin/`，包含 `(auth)`、`(console)` 和 Admin layout。
- 公开页面位于 `apps/web/app/[locale]/(public)/`，用户控制台位于 `apps/web/app/[locale]/(user)/`。
- 旧的 `apps/web/app/admin/**` 页面树已删除。旧 URL 只由 `surface.ts` 进入 308 重定向。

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
apps/web/app/[locale]/(admin)/admin/**
apps/web/app/[locale]/(public)/**
apps/web/app/[locale]/(user)/**
apps/web/test/admin-*.test.ts
apps/web/test/surface.test.ts
apps/web/test/locale-*.test.ts
```

`rg` 盘点确认后台路径主要通过 `adminLocalePath`、`localizedAdminHref`、`adminSwitchPath` 和 `adminPageMetadata` 生成。认证回跳集中在 Admin AuthPanel、Admin Boundary 和 `admin-locale.ts`。API client 继续使用 `/api/v1/admin/**`，不参与页面 locale 重定向。

## 迁移边界

- 新 canonical 页面路径使用 `/{locale}/admin/...`，公开和用户页面使用 `/{locale}/...`。
- 旧 `/admin/{locale}/...`、无 locale `/admin/...` 和 Admin Host 根入口由 Proxy 返回 308。
- User Host 拒绝 `/{locale}/admin/**`，Admin Host 保留 `/api/v1/admin/**` 和共享静态资源访问。
- Admin session、CSRF、MFA、step-up、权限、审计和 API URL 不改变。
- metadata、canonical、语言切换、认证 `returnTo`、邮件链接和 OAuth callback 需要同步更新。
