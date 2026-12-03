# Spec Delta

## Purpose

为 SaaSForge 提供可本地化的公开内容和 SEO 发布能力，使落地页、定价页和博客能够安全预览、发布并被搜索引擎正确发现。

## ADDED Requirements

### Requirement: Public content

系统 SHALL 提供 locale 首页、定价页、博客列表、博客详情和通用落地页。公开内容 MUST 只读取已发布版本。

#### Scenario: Published blog is viewed

- **WHEN** 用户访问已发布博客文章的 locale 路由
- **THEN** 系统返回对应语言的发布版本和公开媒体

#### Scenario: Draft is requested publicly

- **WHEN** 用户访问草稿或已下线内容的公开 URL
- **THEN** 系统返回未找到或不可公开响应，不暴露草稿正文

### Requirement: Content workflow

CMS SHALL 支持草稿、预览、审核、发布和下线。落地页等仍采用审核流程的 CMS 页面保留既有发布版本与回滚要求。博客和产品文档的单语言直接发布与归档以 `localized-content-publishing` 规范为准，直接发布不要求审核或新鲜会话，归档需要新鲜的管理员 MFA 验证。发布动作 MUST 审计操作者、目标条目、语言、审核结果与发布时间。

#### Scenario: Reviewed CMS content is published

- **WHEN** 有权限的后台用户按审核流程发布通过审核的落地页等 CMS 内容
- **THEN** 对应条目可公开访问，系统更新相应页面和索引

#### Scenario: Unapproved reviewed CMS content is published

- **WHEN** 后台用户尝试按审核流程发布未通过审核的落地页等 CMS 草稿
- **THEN** 系统拒绝发布并保留草稿状态

### Requirement: Single-version blog and documentation editing

博客与产品文档 SHALL 按（内容类型、语言、slug）唯一保存当前条目的标题、摘要、正文与 SEO。两种内容共用编辑流程，各自维护导航。每种语言只保存一份内容，后台和审计均不得保存可供恢复的历史正文。

#### Scenario: Create and revise a draft

- **WHEN** 编辑创建条目并多次保存草稿
- **THEN** 系统更新同一条记录，其他语言和类型的同名条目保持各自内容。后台可预览草稿，公开详情返回 404。

#### Scenario: Edit a published entry

- **WHEN** 编辑打开已发布条目并修改正文
- **THEN** 修改仅保留在当前编辑器。访客仍可阅读原文，放弃修改后线上内容保持原样。
- **WHEN** 具备编辑、审核和发布权限的管理员选择“审核并发布”
- **THEN** 服务端校验此次提交的内容，在同一事务替换当前记录、记录审核与发布审计。提交失败时访客仍可阅读原文。

#### Scenario: Save published work for later review

- **WHEN** 编辑要将修改持久保存以便稍后审核
- **THEN** 后台提示该语言的页面将下线。取消操作保持线上内容；确认“转为草稿”后才保存草稿并撤下该语言的公开详情和索引入口。重新审核发布后恢复原 URL。

#### Scenario: Concurrent editing

- **WHEN** 保存、转为草稿、审核或发布时，客户端提交的 updated_at 已过期
- **THEN** 系统返回 409，保留数据库中较新的内容和状态，编辑器保留本次输入供核对。审核过的草稿再次修改后必须重新审核。

### Requirement: SEO metadata

已发布页面 SHALL 支持 title、description、canonical、Open Graph、hreflang 和 JSON-LD。metadata MUST 与当前 locale 和发布版本一致。

#### Scenario: Localized metadata is generated

- **WHEN** 搜索引擎请求英文博客页面
- **THEN** 系统返回英文 title、description、canonical、hreflang 和结构化数据

#### Scenario: Noindex content

- **WHEN** 页面处于草稿、私有、后台或预览状态
- **THEN** 系统输出 noindex 且不加入公开 sitemap

### Requirement: Sitemap and robots

系统 SHALL 为已发布公开页面生成 sitemap 和 robots。sitemap MUST 排除登录区、后台、草稿、私有文件和未发布内容。

#### Scenario: Sitemap contains published pages

- **WHEN** 搜索引擎请求当前 locale 的 sitemap
- **THEN** 系统返回已发布公开 URL 及其语言关联

#### Scenario: Private route is excluded

- **WHEN** sitemap 生成器扫描私有用户路由
- **THEN** 系统排除该路由并保持 robots 规则一致

### Requirement: Public content prerender

系统 SHALL 为已发布的 locale 公开内容生成可缓存的 prerender 页面，并在发布或撤下后更新对应页面和索引。支持回滚的 CMS 页面在回滚后也须重新生成。草稿、预览、后台和私有内容 MUST 不进入 prerender 结果。

#### Scenario: Published content is prerendered

- **WHEN** 已发布的首页、定价页、博客或 CMS 页面被构建或重新验证
- **THEN** 系统生成与当前 locale、发布版本和公开 metadata 一致的页面

#### Scenario: Draft is excluded from prerender

- **WHEN** prerender 生成器扫描草稿、预览或已下线内容
- **THEN** 系统跳过该内容并保持公开路由不可索引

### Requirement: LLM content index

系统 SHALL 提供 `llms.txt` 公开索引，内容只包含已发布的产品、文档和博客页面。索引 MUST 排除登录区、后台、草稿、预览、用户数据和私有文件。

#### Scenario: LLM index contains published content

- **WHEN** 客户端请求公开 `llms.txt`
- **THEN** 系统返回当前发布版本的页面摘要、canonical URL 和可用 locale 链接

#### Scenario: LLM index excludes private content

- **WHEN** 索引生成器扫描用户控制台、后台、草稿或私有文件
- **THEN** 系统不输出对应 URL、标题、正文或对象标识

### Requirement: Documentation and blog content boundary

系统 SHALL 将产品文档与博客作为独立内容类型、导航和索引集合维护。博客列表 MUST 不包含文档页面，文档导航 MUST 不把博客文章当作文档条目。

#### Scenario: Blog and documentation indexes are separated

- **WHEN** 用户访问博客列表或产品文档导航
- **THEN** 系统只返回对应内容类型的已发布页面和 locale 链接

#### Scenario: Documentation publish is isolated

- **WHEN** 操作者发布一篇产品文档或博客文章
- **THEN** 系统只更新对应内容类型的索引、metadata、sitemap 和 `llms.txt` 条目
