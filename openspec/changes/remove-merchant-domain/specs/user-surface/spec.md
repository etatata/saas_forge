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
