# Design

## Context

当前博客和产品文档后台共享 `ContentEditor`，语言由路由参数提供，表单只提交标题和正文。Admin API 已有草稿、审核、批准、单语言发布和双语发布入口，数据库通过 `(kind, locale, slug)` 唯一索引保存当前内容，公开 User API 只返回 `status='published'` 的记录。`seo` 列是 JSON，公开接口原样返回，但博客和文档页面尚未完整消费其中的 SEO 字段。

## Goals / Non-Goals

**Goals:**

- 为博客和产品文档提供显式语言选择和可验证的 slug、标题、正文及 SEO 字段。
- 让单一语言内容可以一次提交、一次事务直接公开，保留后台会话、权限和审计边界。
- 统一博客和文档页面的 SEO metadata、Open Graph 和 JSON-LD 回退规则。
- 归档单一语言内容并让公开索引、sitemap 和 `llms.txt` 同步排除。
- 保留历史数据库数据和旧内容调用的可读取能力。

**Non-Goals:**

- 不改变落地页、站点设计或其他内容类型的既有审核发布流程。
- 不引入多版本历史、内容对比或恢复历史正文能力。
- 不允许后台操作者覆盖 canonical、hreflang 或 robots 的系统规则。
- 不在本变更中增加完整媒体库，Open Graph 图片只接受已验证的受控对象引用。

## Decisions

### 直接发布使用现有发布入口的扩展请求

扩展 `/api/v1/admin/content/publish`，博客和文档请求携带完整的 `kind`、`locale`、`slug`、`title`、`body` 和 `seo`。服务端根据 `kind` 进入直接发布用例。旧的仅含 `locale` 和 `slug` 的请求继续保留给未纳入本变更的兼容内容，避免无关调用方同时迁移。OpenAPI 使用请求体的兼容分支表达两种行为。

`/api/v1/admin/content/draft`、`/api/v1/admin/content/review` 和 `/api/v1/admin/content/publish-localized` 不再由博客和文档页面调用。接口实现对这两种内容类型返回明确的废弃错误，落地页保留现有状态流程。

### 直接发布采用单事务 upsert

内容模块新增直接发布用例和存储操作。事务按 `(kind, locale, slug)` 插入或更新当前记录，写入标题、正文、SEO JSON、`status='published'`、`published_at` 和 `updated_at`，随后写入发布审计。更新已发布记录时保持 URL 不变，不生成历史正文。

历史 `review_status` 列继续保留。直接发布写入兼容值 `approved`，但直接发布用例不读取该列，也不调用审核接口。归档将内容设置为 `archived`，重新直接发布时同一条记录恢复为 `published`。

### 权限与敏感操作

直接发布和归档只要求 `content.publish`，继续经过后台来源、CSRF、会话和操作审计。直接发布不检查高危操作的新鲜会话，归档和撤回仍检查新鲜的管理员 MFA 验证。`content.configure` 和 `content_review` 不再参与博客和文档的发布路径。审计只保存内容类型、语言、slug、操作结果和时间，不保存正文和 SEO 图片签名材料。

### SEO 输入与回退

后台表单将 SEO 字段映射到 `seo` JSON，字段约束如下。

- `title` 必填时限制为可显示的短文本，缺省回退到内容标题。
- `description` 为可选摘要，限制为纯文本，缺省回退到博客摘要或内容标题。
- `ogTitle` 缺省回退到 SEO 标题。
- `ogDescription` 缺省回退到 SEO 描述。
- `ogImage` 只能引用已验证的受控媒体对象，缺省使用站点默认分享图。

canonical、hreflang 和 robots 由当前公开路由及发布状态计算。输入中的任意 canonical、robots 或未验证外部图片字段都被忽略或拒绝。`seo` 保持 JSON 存储以兼容既有数据，但新增字段由内容用例统一校验。

### 公开页面 metadata 映射

博客详情页从 `entry.seo` 读取 title、description、Open Graph 字段，并生成包含标题、描述、URL、语言和发布时间的 Article JSON-LD。文档详情页采用相同的 title、description、Open Graph 和 canonical 规则，并生成文档类型 JSON-LD。公开列表使用 `seo.description` 作为摘要回退来源。

公开 User API、sitemap 和 `llms.txt` 继续以 `status='published'` 作为唯一公开条件。归档或不存在的语言不会出现在对应列表和索引中。

### 前端表单

`ContentEditor` 增加语言下拉框，保留 slug、标题和正文字段，新增 SEO 标题、描述、Open Graph 标题、Open Graph 描述和图片引用输入。提交按钮改为“直接发布”，预览和归档保留，审核、保存草稿、批准、转为草稿和双语发布按钮移除。直接发布不打开 step-up 对话框，归档继续打开该对话框。

### 方案取舍

新增独立的 `publish-direct` 接口可以保持旧发布接口不变，但会形成两套发布语义和更多兼容路径。扩展现有发布入口并按内容类型分支，能复用权限、审计和客户端 transport，同时让旧内容调用保持可用，因此采用扩展现有入口。

彻底删除 `review_status` 和审核接口会扩大迁移范围并影响历史数据读取。本变更保留数据库列和兼容接口分支，只关闭博客和文档的审核路径，后续若所有内容类型统一直接发布，再单独规划清理变更。

## Risks / Trade-offs

- [Risk] 直接发布会让已公开页面立即替换。→ [Mitigation] 保留明确的直接发布按钮、权限、CSRF、事务审计和受保护的归档操作。
- [Risk] 单语言独立发布会产生只有一种语言公开的 slug。→ [Mitigation] 公开页面按语言独立读取，后台显示当前语言状态，不把另一语言缺失当作发布错误。
- [Risk] 历史 SEO JSON 结构不统一。→ [Mitigation] 读取时使用字段级回退，写入时由用例校验新字段，保留未知字段读取兼容。
- [Risk] Open Graph 图片可能引用失效或未授权对象。→ [Mitigation] 发布前验证受控媒体引用，失败时使用默认图片或拒绝请求。
- [Risk] 保留旧接口可能让调用方继续尝试审核博客和文档。→ [Mitigation] 对这两种 `kind` 返回明确的废弃错误，并在 OpenAPI 与前端移除旧入口。

## Migration Plan

1. 先增加直接发布存储用例、SEO 校验和 API 测试，确认旧内容仍可读取。
2. 更新 Admin API、OpenAPI、生成类型和后台表单，启用单语言直接发布。
3. 修正博客和文档 metadata 读取路径，补齐公开页面和索引测试。
4. 在临时数据库执行迁移和发布回归，确认已有草稿、已发布和归档内容的公开边界。
5. 若验证失败，回滚前端和 API 发布入口即可恢复旧审核流程。数据库 `review_status` 不删除，因此不需要数据恢复脚本。

## Open Questions

无。SEO 图片字段采用受控媒体引用，站点默认分享图由现有站点配置提供。
