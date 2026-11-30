# Proposal

## Why

SaaSForge 当前用户端通过 URL 的 `locale` 段提供 `zh-CN` 和 `en-US` 页面，但用户只能手动修改地址，公开页、认证页和用户控制台之间缺少一致的语言入口。需要在所有用户端 locale 路由提供可访问的全局切换能力，并保持深层路径、认证状态参数和页面语言声明一致。

## What Changes

- 在 `app/[locale]/layout.tsx` 的共享用户端 Header 中提供全局语言切换入口。
- 切换时保留当前 `/{locale}` 路由后的完整路径，覆盖公开页面、认证页面和用户控制台及工作空间页面。
- 按路由安全保留必要的查询参数，包括认证 token、筛选参数和安全的 `returnTo`，并将内部 `returnTo` 的 locale 前缀同步到目标语言。
- 对 OAuth 一次性回调流程提供安全边界，避免复制 `code`、`state` 或打断当前回调状态。
- 语言选项遵循站点已启用 locale，提供当前语言标记、键盘可达链接和本地化辅助标签。
- 根据请求路径设置服务端 HTML `lang`，使首屏声明与页面 locale 一致。
- 为路径转换、查询参数处理、组件可访问性和公开/认证/受保护页面切换补充测试。

## Capabilities

### New Capabilities

- `internationalization/locale-switching`: 用户端跨页面语言切换、路径与查询参数保持、认证流程边界和 HTML 语言声明。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立独立能力规范。

## Impact

- 影响 Next.js 用户端 locale layout、根 layout、请求 proxy、国际化路由辅助函数和语言切换 UI 组件。
- 影响用户端公开页面、认证页面、用户控制台和工作空间页面的导航行为。
- 不新增后端 API、数据库字段、会话 Cookie 或语言偏好持久化。
- `/admin` 继续作为没有 locale 路由的独立后台入口，后台语言切换需要另行规划。
