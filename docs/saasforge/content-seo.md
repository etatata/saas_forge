# 内容与 SEO 验收

- 公开内容只从 `content.Service.Published` 和已发布 CMS 条目生成。
- 草稿、审核中内容和后台路由不进入 sitemap。
- `canonical`、`hreflang`、JSON-LD、sitemap 和 robots 由 locale 页面和 `app/sitemap.ts`、`app/robots.ts` 提供。
- 用户控制台使用 `saasforge_session` 会话保护，后台 API 使用独立的签名 `saasforge_admin_session` 和 CSRF header。
- 公开页面可缓存，用户控制台和后台页面必须使用动态会话边界。

页面入口和范围以 `openspec/changes/establish-saasforge-template/page-plan.md` 为准。
