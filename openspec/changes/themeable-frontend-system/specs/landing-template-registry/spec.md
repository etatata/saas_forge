# Spec Delta

## Purpose

为 SaaSForge 提供受控的公开落地页模板注册表，使模板可以按环境、workspace 和 locale 发布与回滚，并让服务端渲染、SEO metadata、prerender、sitemap 和 `llms.txt` 始终使用同一个公开版本。

## ADDED Requirements

### Requirement: Template registry

系统 SHALL 维护公开落地页模板注册表。每个模板 MUST 具有稳定 key、版本、支持的 locale、可用状态、SEO 能力声明和已登记的页面入口。

#### Scenario: Registered template is available

- **WHEN** 模板通过结构校验并登记到当前环境
- **THEN** 系统保存模板元数据并允许发布配置引用该模板 key

#### Scenario: Template entry is incomplete

- **WHEN** 模板缺少稳定 key、页面入口、locale 能力或 SEO 能力声明
- **THEN** 系统拒绝登记且不允许它出现在可选模板列表中

### Requirement: Published template selection

系统 SHALL 按环境、workspace 和 locale 保存已发布的模板选择。公开请求 MUST 只读取已发布选择，并使用选择对应的模板版本生成页面。

#### Scenario: Published template is selected

- **WHEN** 用户访问某 workspace 的已启用 locale 首页
- **THEN** 服务端根据该 workspace 的已发布选择渲染对应模板版本

#### Scenario: Draft selection is requested publicly

- **WHEN** 管理员保存了模板草稿但尚未发布，且用户访问公开首页
- **THEN** 公开页面继续使用上一版已发布选择，不暴露草稿模板信息

### Requirement: Deterministic template fallback

系统 MUST 为未知、未发布、已撤销、locale 不支持或版本不可用的模板选择使用环境默认模板。回退结果 MUST 可观测，并且不能导致公开请求返回任意组件入口。

#### Scenario: Selected template is revoked

- **WHEN** 已发布模板在请求前被撤销
- **THEN** 页面使用同 locale 的默认模板，响应保持可渲染，并记录模板回退原因

#### Scenario: Locale is unsupported

- **WHEN** workspace 选择的模板不支持请求的 locale
- **THEN** 系统使用该 locale 的默认模板，不把其他 locale 的页面内容拼接到当前页面

### Requirement: Server and client template parity

服务端渲染、客户端 hydration、预览和重新验证 SHALL 使用同一模板版本和同一已发布主题配置。模板切换 MUST 不产生 hydration 错误或未授权的客户端模板加载。

#### Scenario: Published page hydrates

- **WHEN** 浏览器加载服务端生成的公开首页并完成 hydration
- **THEN** 客户端继续使用服务端选择的模板版本，页面结构和主题 token 保持一致

#### Scenario: Preview is opened

- **WHEN** 有权限的管理员打开带有有效预览令牌的模板预览
- **THEN** 系统仅在预览上下文中展示草稿模板，并输出 noindex、禁止进入公开 sitemap 和 `llms.txt`

### Requirement: SEO and index consistency

公开模板 SHALL 生成与当前 locale、已发布内容和模板版本一致的 title、description、canonical、Open Graph、hreflang 和 JSON-LD。sitemap、robots 和 `llms.txt` MUST 排除草稿、预览、后台和私有页面。

#### Scenario: Published template is indexed

- **WHEN** 搜索引擎请求已发布 locale 首页及其索引文件
- **THEN** 页面 metadata、canonical、hreflang、sitemap 和 `llms.txt` 引用同一公开模板和内容版本

#### Scenario: Template is unpublished

- **WHEN** 模板选择被撤销或页面处于预览状态
- **THEN** 页面输出 noindex，且对应 URL 不出现在 sitemap 或 `llms.txt`

### Requirement: Template configuration isolation

模板选择 SHALL 按环境和 workspace 隔离，用户端和公开页面 MUST 不能读取其他 workspace 的草稿、版本或模板入口。后台预览和发布 MUST 使用独立后台权限与审计记录。

#### Scenario: User reads public template

- **WHEN** 用户访问自己有权查看的 workspace 公开首页
- **THEN** 系统只返回该 workspace 当前 locale 的已发布模板结果

#### Scenario: User accesses another workspace draft

- **WHEN** 用户携带其他 workspace 的模板标识或预览令牌请求页面
- **THEN** 系统拒绝请求，不返回模板入口、草稿内容或版本状态

### Requirement: Template lifecycle audit

模板登记、发布、撤销、回滚和预览令牌签发 SHALL 记录操作者、workspace、模板 key、版本、原因、结果和幂等键，并支持回滚到最近一个可用版本。

#### Scenario: Template is published

- **WHEN** 有权限的管理员发布已通过校验的模板选择
- **THEN** 系统创建新的生效记录、触发公开页面重新验证，并写入审计事件

#### Scenario: Publish request is retried

- **WHEN** 同一幂等键的模板发布请求重复提交
- **THEN** 系统返回原发布结果且不重复触发重新验证或审计事件
