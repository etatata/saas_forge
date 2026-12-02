# Proposal

## Why

用户端空间设置已经通过 `/[locale]` 路由接收 `zh-CN` 和 `en-US`，但英文页面的主内容仍由组件内中文字符串渲染。用户在加载、鉴权失败、保存、创建空间和切换空间等状态下也会回到中文，导致语言切换无法覆盖完整工作流程。

本变更补齐工作空间设置及其关联状态的双语消息，统一使用现有 `next-intl` 运行时，并为页面和日期格式增加可重复的 locale 验收。

## What Changes

- 将工作空间设置页的标题、导航、空间列表、角色、表单、对话框、提示、错误和异步状态迁移到 `zh-CN` 与 `en-US` 消息目录。
- 将工作空间限制提示和成员费用上限交互接入同一消息命名空间。
- 使用显式的页面 locale 格式化团队邀请有效期，避免依赖浏览器默认区域。
- 保留 `/[locale]/app/workspaces/[wid]/settings` 和 `/team` 路由、空间权限、默认空间切换、会话及 API 契约。
- 增加 `zh-CN` 与 `en-US` 的设置页渲染和消息完整性测试，覆盖正常、加载、鉴权、错误、受限和对话框状态。
- 收敛工作空间固定文案的来源，避免主组件硬编码和组件内重复维护双语常量。

## Capabilities

### New Capabilities

- `internationalization/workspace-settings`: 工作空间设置及关联团队管理页面的双语界面消息、状态反馈和区域格式化。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立独立的工作空间设置国际化能力规范。

## Impact

- 影响 `apps/web/components/workspaces/workspace-settings.tsx`、`team-settings.tsx`、`workspace-files.tsx`、`restriction-notice.tsx`、`member-fee-settings.tsx` 及工作空间设置路由。
- 影响 `apps/web/messages/zh-CN.json`、`apps/web/messages/en-US.json` 和前端 locale 测试工具。
- 不修改 User API、Admin API、Worker、数据库、认证 Cookie、空间权限模型或 API 错误码契约。
- 页面计划沿用 `workspace-default-navigation` 中的 WDN-004 和 WDN-005，不新增图稿或路由入口。
