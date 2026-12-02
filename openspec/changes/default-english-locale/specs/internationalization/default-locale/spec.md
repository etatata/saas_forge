# Spec Delta

## Purpose

为 SaaSForge 建立统一的英文默认 locale 行为，使无 locale 入口、非法 locale 回退、认证回跳、Admin 根入口和公开站点读取在相同默认语言下工作，同时保留显式中文路径和现有语言切换边界。

## ADDED Requirements

### Requirement: English default locale

系统 SHALL 将 `en-US` 作为用户端、Admin 和公开站点在缺少有效 locale 时的默认语言。

#### Scenario: User opens a locale-less entry

- **WHEN** 用户访问用户端没有 locale 的入口
- **THEN** 系统将用户带到对应的 `/en-US/...` 地址，并加载英文消息和文档语言

#### Scenario: Admin opens its root entry

- **WHEN** 用户访问 Admin Host 的根路径或无 locale 的 Admin 入口
- **THEN** 系统将用户带到 `/en-US/admin` 或对应的 `/en-US/admin/...` 地址

### Requirement: Explicit locale remains authoritative

系统 SHALL 使用 URL 中明确的 `zh-CN` 或 `en-US` 作为页面语言，并保留两种 locale 的 canonical 路径和语言切换行为。

#### Scenario: User opens an explicit Chinese path

- **WHEN** 用户访问 `/zh-CN/**` 页面
- **THEN** 页面加载中文消息、中文文档语言和对应的中文 metadata

#### Scenario: User opens an explicit English path

- **WHEN** 用户访问 `/en-US/**` 页面
- **THEN** 页面加载英文消息、英文文档语言和对应的英文 metadata

### Requirement: Invalid locale fallback

系统 SHALL 将缺失或不支持的 locale 回退到 `en-US`，并让路径辅助函数、消息加载和文档语言解析使用同一默认值。

#### Scenario: Unsupported locale is resolved

- **WHEN** 路径、请求头或辅助函数收到不支持的 locale
- **THEN** 系统使用 `en-US` 作为解析结果，不产生混合 locale 的页面或回跳地址

#### Scenario: Message locale is missing

- **WHEN** 请求级消息配置没有收到有效 locale
- **THEN** 系统加载 `en-US` 消息目录，并将请求 locale 标记为 `en-US`

### Requirement: English authentication fallback

用户端和 Admin 的认证、会话失效和旧入口兼容逻辑 SHALL 在缺少有效 locale 时生成英文登录、注册、控制台和 Admin 登录地址。

#### Scenario: User session requires authentication

- **WHEN** 无有效 locale 的用户端会话失效并需要登录
- **THEN** 系统生成 `/en-US/login`，并保留经过安全校验的 `returnTo`

#### Scenario: Admin session requires authentication

- **WHEN** Admin 会话失效且请求没有有效 locale
- **THEN** 系统生成 `/en-US/admin/login`，并保留允许的后台返回路径

#### Scenario: Legacy auth entry is used

- **WHEN** 用户访问没有 locale 的旧认证入口并携带邀请 token 或安全回跳
- **THEN** 系统跳转到对应的 `/en-US/...` 地址，并只保留既有 allowlist 允许的参数

### Requirement: Public site default locale

公开站点设计、首页内容和公开站点读取端点在省略 locale 或收到非法 locale 时 SHALL 使用 `en-US`，并保持显式 locale 的内容和 metadata 选择。

#### Scenario: Site design locale is omitted

- **WHEN** 公开站点设计读取请求没有 locale 查询参数
- **THEN** 系统读取并返回 `en-US` 的已发布站点设计配置

#### Scenario: Site design locale is invalid

- **WHEN** 公开站点设计读取请求携带不支持的 locale
- **THEN** 系统按 `en-US` 解析或返回既有的明确参数错误，且不回退到中文配置

### Requirement: Locale detection remains deterministic

系统 SHALL 继续以 URL locale 为首要语言事实，并保持关闭浏览器 `Accept-Language` 和隐式 Cookie locale 检测。

#### Scenario: Browser prefers Chinese

- **WHEN** 浏览器请求没有 locale 的入口且 `Accept-Language` 优先为中文
- **THEN** 系统仍使用 `en-US` 默认入口，用户可以通过显式中文 URL 或语言切换进入 `zh-CN`

#### Scenario: Explicit locale conflicts with browser preference

- **WHEN** 浏览器偏好与 URL 中的显式 locale 不一致
- **THEN** 系统按 URL locale 渲染，不自动重写路径

### Requirement: Default locale does not alter profile language contract

默认入口切换 SHALL 不修改用户 profile 的 `uiLocale` 数据契约、历史 profile、邮件通知语言和用户生成内容语言。

#### Scenario: Existing profile is loaded

- **WHEN** 用户从默认英文入口读取 profile
- **THEN** 系统保持 profile 的现有 `uiLocale` 值和 API 契约，不执行隐式迁移

#### Scenario: User-generated content is displayed

- **WHEN** 用户查看 prompt、文件名或 AI 输出
- **THEN** 系统保留原始内容及其业务语言事实，不按默认 locale 重写内容
