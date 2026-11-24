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

CMS SHALL 支持草稿、预览、审核、发布、下线和版本回滚。发布动作 MUST 记录操作者、审核结果、版本和发布时间。

#### Scenario: Content is published

- **WHEN** 有权限的后台用户发布通过审核的内容版本
- **THEN** 系统生成新的发布版本并更新公开页面索引

#### Scenario: Unapproved content is published

- **WHEN** 后台用户尝试发布未通过审核的草稿
- **THEN** 系统拒绝发布并保留草稿状态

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

系统 SHALL 为已发布的 locale 公开内容生成可缓存的 prerender 页面，并在发布或回滚后触发对应页面重新生成。草稿、预览、后台和私有内容 MUST 不进入 prerender 结果。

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
