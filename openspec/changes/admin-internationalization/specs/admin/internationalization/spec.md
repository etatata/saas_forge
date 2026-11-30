# Spec Delta

## Purpose

为独立 Admin 页面提供可分享、可访问且与后台权限边界一致的多语言能力，使认证页、控制台导航和业务管理页面能够在 `zh-CN` 与 `en-US` 之间切换，同时保持 Admin API、会话、MFA、CSRF 和审计事实不变。

## ADDED Requirements

### Requirement: Canonical admin locale routes

后台用户页面 SHALL 使用 `/admin/[locale]/...` canonical 路由，首版支持 `zh-CN` 和 `en-US`。Admin API SHALL 继续使用无 locale 的 `/api/v1/admin/**` 路径。

#### Scenario: Admin opens the English console

- **WHEN** 管理员访问 `/admin/en-US` 并通过 Admin session 校验
- **THEN** 系统展示英文后台概览，并继续使用独立的 Admin API 和权限校验

#### Scenario: Admin switches a deep route

- **WHEN** 管理员在 `/admin/zh-CN/ai-calls/attempt-1` 选择 English
- **THEN** 系统导航到 `/admin/en-US/ai-calls/attempt-1`，并保留动态资源标识

#### Scenario: Unsupported admin locale

- **WHEN** 管理员访问未启用的 Admin locale
- **THEN** 系统返回明确的路由错误或受控回退到默认 `zh-CN`，且不会加载任意未登记语言资源

### Requirement: Legacy admin route compatibility

旧 `/admin/**` 页面入口 SHALL 通过永久重定向进入默认语言的 canonical 路由，并安全保留必要的查询参数。重定向 MUST 保持 admin host 和 `/admin` 路径边界。

#### Scenario: Legacy login route redirects

- **WHEN** 用户访问 `/admin/login`
- **THEN** 系统返回 308 并导航到 `/admin/zh-CN/login`

#### Scenario: Legacy activation route preserves token

- **WHEN** 用户访问携带激活 token 的 `/admin/activate?token=invite-1`
- **THEN** 系统返回 308 到 `/admin/zh-CN/activate?token=invite-1`，并保留 token 的 URL 编码

#### Scenario: Legacy route drops unsafe return path

- **WHEN** 旧路径包含指向外部站点或以 `//` 开头的 `returnTo`
- **THEN** 重定向结果不携带该 `returnTo` 参数

#### Scenario: Retired operating parameters page

- **WHEN** 管理员查看导航、概览或访问中英文及旧版运营参数地址
- **THEN** 导航与概览不显示运营参数入口，三个地址均返回 404。

### Requirement: Locale-aware admin authentication

Admin 登录、激活、验证邮箱和重置密码页面 SHALL 使用当前 locale 的文案、metadata 和返回路径。语言切换 MUST 保留合法 token 和安全的内部 `returnTo`，且不得改变 Admin session audience、MFA 或 CSRF 语义。

#### Scenario: Unauthenticated console request uses the current locale

- **WHEN** 未登录用户访问 `/admin/en-US/users`
- **THEN** 系统将用户带到 `/admin/en-US/login`，并以安全 `returnTo` 保存原始后台路径

#### Scenario: Admin login preserves the admin audience

- **WHEN** 管理员在 `/admin/en-US/login` 使用有效密码和 MFA 完成登录
- **THEN** 系统创建或读取 `admin` audience 的会话，用户可返回目标后台路径，user session 不会被当作 Admin session

#### Scenario: Activation token remains single-use

- **WHEN** 用户在 `/admin/en-US/activate?token=token-1` 完成激活
- **THEN** 系统使用原 token 完成一次 Admin 激活，消费规则、有效期和 MFA 绑定规则保持不变

### Requirement: Localized admin interface

后台认证页、Header、侧边栏、权限名称、状态、错误、空状态、step-up 对话框和业务页面 SHALL 从按 locale 解析的 Admin message catalog 渲染。稳定权限、section 和 group 标识 MUST 与展示语言解耦。

#### Scenario: Navigation follows the selected locale

- **WHEN** 已授权管理员在 `en-US` 后台打开控制台导航
- **THEN** 导航分组、页面名称、权限提示和账号入口显示英文，并继续只展示当前权限允许的页面

#### Scenario: Error code has localized presentation

- **WHEN** Admin API 返回稳定错误 code `FORBIDDEN` 或 `REAUTHENTICATION_REQUIRED`
- **THEN** 后台根据当前 locale 显示对应语言的错误文本，同时保留原始 code 供日志和测试识别

### Requirement: Locale-aware admin formatting and metadata

Admin 页面初始 HTML 的 `lang`、页面 metadata、日期、时间、数字和金额格式 MUST 使用当前 locale。后台页面 SHALL 保持 noindex，不得进入用户端公开导航或公开 sitemap。

#### Scenario: English admin document metadata

- **WHEN** 用户访问 `/admin/en-US/providers`
- **THEN** 初始 HTML 声明 `lang="en-US"`，页面标题和可见时间格式使用 English locale，并返回 noindex metadata

#### Scenario: Chinese admin document metadata

- **WHEN** 用户访问 `/admin/zh-CN/providers`
- **THEN** 初始 HTML 声明 `lang="zh-CN"`，页面标题和可见时间格式使用简体中文 locale

### Requirement: Admin security and API boundary preservation

Admin locale 路由 SHALL 复用现有 Admin host、Admin session、CSRF、step-up、权限和审计边界。切换 locale 不得改变后端 API URL、权限结果、审计主体或资源授权范围。

#### Scenario: User session cannot enter localized admin

- **WHEN** 普通 user session 访问 `/admin/en-US` 或 `/api/v1/admin/session`
- **THEN** 系统拒绝访问并保持 user 与 admin 身份域隔离

#### Scenario: High-risk action keeps step-up and audit

- **WHEN** Admin 在 `/admin/en-US` 执行需要 step-up 的高风险操作
- **THEN** 系统仍要求 MFA 重新验证，并按原 Admin 身份、目标资源和原因写入审计

### Requirement: Default locale for admin transactional email

本变更阶段的 Admin 验证、重置和激活邮件 SHALL 继续使用默认 `zh-CN` 模板和 `/admin/zh-CN/...` 链接。邮件 locale 偏好、localized outbox 和英文邮件模板属于后续变更。

#### Scenario: Admin activation email uses the default locale

- **WHEN** 管理员账号被创建并触发激活邮件
- **THEN** 邮件正文使用 `zh-CN` 模板，激活链接指向 `/admin/zh-CN/activate?token=...`

#### Scenario: Admin reset email keeps the existing security flow

- **WHEN** Admin 请求重置密码邮件
- **THEN** 邮件使用默认中文模板，链接指向 `/admin/zh-CN/reset-password?token=...`，token 单次消费和 MFA 约束保持不变
