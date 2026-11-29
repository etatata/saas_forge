# Spec Delta

## Purpose

让 locale 用户端和运行配置只使用 user 语义，并移除旧 merchant 页面入口。

## ADDED Requirements

### Requirement: Locale user surface

用户端 SHALL 通过 `/{locale}/...` 进入认证和控制台页面，运行时 surface 名称 SHALL 为 `user`。

#### Scenario: Locale user session

- **WHEN** 用户访问受保护的 locale 控制台
- **THEN** 页面使用 user session、user cache scope 和 user API client

### Requirement: Legacy merchant routes are unavailable

旧 `/login`、`/spaces`、`/account`、`/w/**` 和 `(merchant)` 页面 SHALL 从构建入口删除，访问旧路径返回 404。

#### Scenario: Legacy path request

- **WHEN** 用户访问旧 merchant URL
- **THEN** Next.js 返回 404，页面不执行旧认证或业务逻辑

### Requirement: User runtime configuration

运行时 SHALL 使用 USER_ORIGIN、USER_BACKEND_URL 和 USER_DB_MAX_OPEN_CONNS 等 user 配置，不读取 MERCHANT_* fallback。

#### Scenario: User configuration startup

- **WHEN** 服务启动并读取环境配置
- **THEN** 连接池、邀请链接和 API proxy 使用 USER_* 配置，缺失 user 配置时明确失败

### Requirement: Active user content

当前页面、邮件、Admin 文案和公开契约 SHALL 使用通用 SaaSForge 或 user 命名。历史证据可以保留原始 merchant 文本并标记 historical-only。

#### Scenario: Active source scan

- **WHEN** 执行 active source 清零检查
- **THEN** 当前源码、配置、契约和文案不包含 merchant 或店映品牌文本

### Requirement: Generic SaaS active surface

用户端和公开站点 SHALL 只暴露通用身份、workspace、订阅支付、credits、AI、通知、内容和平台配置能力。视频、营销、分镜、镜头、作品和系统媒体资产页面 MUST 通过独立扩展接入，不能成为默认模板入口。

#### Scenario: Generic user navigation

- **WHEN** 已登录用户从 locale 控制台打开用户导航和通知、计费、AI 页面
- **THEN** 页面使用通用 SaaS 术语和配置驱动的能力入口，不显示视频制作或营销流程专属入口

#### Scenario: Vertical route unavailable

- **WHEN** 用户访问已从 active baseline 移除的视频、营销、分镜、镜头或作品路径
- **THEN** 系统返回约定的 404 或退役响应，页面不执行垂直业务逻辑

#### Scenario: Config-driven public pages

- **WHEN** 站点配置提供品牌、价格、locale、SEO 和 provider 默认值
- **THEN** 公开布局、定价、落地页、文档、博客和注册页面读取配置，并保留默认 SaaSForge 配置的可验证结果

#### Scenario: Active SaaS source scan

- **WHEN** 执行 active source 清零检查
- **THEN** 当前用户端、公开页面、配置和契约不包含 merchant、店映或 video、marketing、storyboard、product-still 等垂直产品词，历史证据目录按排除清单处理
