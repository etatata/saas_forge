# Spec Delta

## Purpose

为所有用户端 locale 路由提供一致、可访问且不会破坏认证状态的语言切换能力，使公开页面、认证流程、用户控制台和工作空间能够沿用当前页面上下文切换到已启用语言。

## ADDED Requirements

### Requirement: Global user-surface locale switching

用户端所有 `/[locale]` 路由 SHALL 提供当前页面的已启用语言切换入口，并将用户带到目标语言的同一页面路径。后台 `/admin` 路由属于独立页面表面，不受此入口影响。

#### Scenario: User switches a public deep route

- **WHEN** 用户在 `/zh-CN/blog/launch` 访问语言切换入口并选择 `en-US`
- **THEN** 系统导航到 `/en-US/blog/launch`，并保留该页面的动态路径段

#### Scenario: User switches a protected workspace route

- **WHEN** 用户在 `/zh-CN/app/workspaces/acme/settings/team` 访问语言切换入口并选择 `en-US`
- **THEN** 系统导航到 `/en-US/app/workspaces/acme/settings/team`，并继续使用当前用户会话进行目标页面权限校验

### Requirement: Navigation context preservation

语言切换 SHALL 保留当前页面需要的查询参数，并 SHALL 只保留安全的内部认证返回路径。内部 `returnTo` 的 locale 前缀 MUST 与目标语言一致，外部返回地址 MUST 被丢弃。

#### Scenario: Invitation registration keeps its token

- **WHEN** 用户在携带邀请 token 的 `/zh-CN/register` 页面切换到 `en-US`
- **THEN** 目标地址仍包含同一个经过 URL 编码的邀请 token，并使用 `/en-US/register`

#### Scenario: Login return path follows the selected locale

- **WHEN** 用户从 `/zh-CN/login?returnTo=%2Fzh-CN%2Fapp` 切换到 `en-US`
- **THEN** 目标地址为 `/en-US/login?returnTo=%2Fen-US%2Fapp`

#### Scenario: Unsafe return path is removed

- **WHEN** 当前页面的 `returnTo` 指向外部 URL 或以 `//` 开头
- **THEN** 目标地址不携带该 `returnTo` 参数

### Requirement: OAuth callback boundary

OAuth 回调处于一次性状态消费期间时，系统 MUST 保持回调参数和客户端状态绑定在当前 locale，不得提供会复制一次性回调参数的语言切换导航。

#### Scenario: Callback page does not interrupt the OAuth flow

- **WHEN** 用户访问 `/en-US/oauth/callback` 且页面正在处理 provider 返回的 `code` 和 `state`
- **THEN** 页面不提供会离开当前回调路径的语言切换入口，当前 OAuth 处理继续使用 `en-US` 回调地址

### Requirement: Accessible locale control

语言切换入口 SHALL 使用可键盘访问的导航链接，明确标识语言名称和当前语言状态，并在当前站点只启用一种语言时隐藏不可用的替代项。

#### Scenario: Active locale is announced

- **WHEN** 用户在 `en-US` 页面查看语言切换入口
- **THEN** English 选项带有当前语言标记，简体中文选项带有可识别的目标语言名称，两个入口均可通过键盘聚焦

#### Scenario: Disabled locale is not offered

- **WHEN** 站点配置只启用 `zh-CN`
- **THEN** 页面不显示指向未启用 locale 的切换入口

### Requirement: Document language follows the route

用户端页面的服务端 HTML 文档语言 MUST 与 URL 中已解析的 locale 一致，默认语言和不支持 locale 的受控回退 MUST 保持现有路由规则。

#### Scenario: English document declares English

- **WHEN** 用户访问 `/en-US` 下的任意用户端页面
- **THEN** 初始 HTML 文档声明 `lang="en-US"`

#### Scenario: Chinese document declares Chinese

- **WHEN** 用户访问 `/zh-CN` 下的任意用户端页面
- **THEN** 初始 HTML 文档声明 `lang="zh-CN"`
