# Proposal

## Why

Admin 总览页目前主要提供业务模块目录，侧栏和首页卡片重复呈现相同入口。运营人员进入后台后看不到待办、异常、最近活动或系统健康状态，宽屏留白、入口等权和窄屏内部滚动也降低了任务定位效率。

## What Changes

- 将 Admin 总览从静态模块目录调整为任务导向的运营入口，提供待处理事项、异常状态、最近活动和系统健康摘要。
- 收敛侧栏与总览的重复导航，保留清晰的主入口和按权限过滤的模块访问。
- 为总览卡片补充状态、计数、描述和最近活动信息，建立模块优先级和空状态。
- 将窄屏 Admin 导航改为可折叠或抽屉式交互，避免固定高度的内部滚动导航。
- 统一模块图标、链接颜色、hover、focus-visible、disabled 和状态反馈使用现有主题 token，并验证亮色和暗色模式的可读性。
- 为常用模块提供高频和最近使用入口，并保持 locale、权限和 Admin Host 边界。
- 补充键盘、读屏、窄屏和宽屏验收，覆盖无数据、加载、错误、权限不足和服务不可用状态。

## Capabilities

### New Capabilities

- `admin/admin-overview`: 面向运营任务的 Admin 总览、状态摘要、模块优先级、权限过滤和响应式入口行为。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立独立的 Admin 总览能力规范。

## Impact

- 影响 `apps/web/components/admin/admin-overview.tsx`、`apps/web/components/admin/admin-shell.tsx` 以及相关 Admin 页面组件。
- 可能新增 Admin 总览读取状态所需的 User/Admin API client 调用和后端只读接口，具体以 design 和 spec 为准。
- 影响 `apps/web/messages/zh-CN.json`、`apps/web/messages/en-US.json`、主题 token 和 Admin 页面测试。
- 不改变 Admin 权限模型、Admin Host、认证边界、locale URL、业务写入接口或既有模块页面的业务行为。
