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
