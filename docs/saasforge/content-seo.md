# 内容与 SEO 验收

- 公开内容只从 `content.Service.Published` 和已发布 CMS 条目生成。
- 博客和产品文档按 `kind`、`locale`、`slug` 维护一个当前记录，后台使用 `content.publish` 直接发布单一语言。另一语言可以独立发布，归档只影响所选语言。
- 博客和产品文档不再经过草稿、审核、批准或双语发布流程。兼容入口对这两类内容返回 410，落地页仍保留旧流程。
- 直接发布使用后台会话、`content.publish` 权限、来源校验、CSRF 和审计，不要求高危操作的新鲜会话。归档和撤回仍需要 6 位管理员 MFA 重新验证。
- `seo.title`、`seo.description`、`seo.ogTitle`、`seo.ogDescription` 和受控 `/media/` `seo.ogImage` 由服务端规范化，缺失字段按标题和描述回退。
- 草稿、归档、审核中内容和后台路由不进入 sitemap。
- `canonical`、`hreflang`、JSON-LD、sitemap 和 robots 由 locale 页面和 `app/sitemap.ts`、`app/robots.ts` 提供。
- 用户控制台使用 `saasforge_session` 会话保护，后台 API 使用独立的签名 `saasforge_admin_session` 和 CSRF header。
- 公开页面可缓存，用户控制台和后台页面必须使用动态会话边界。

页面入口和范围以 `openspec/changes/establish-saasforge-template/page-plan.md` 为准。
