# Design

## Context

当前 Admin 总览由 [admin-overview.tsx](../../../../apps/web/components/admin/admin-overview.tsx) 将 `consoleNavigationGroups` 直接渲染为模块卡片，侧栏由 [admin-shell.tsx](../../../../apps/web/components/admin/admin-shell.tsx) 再次渲染完整模块列表。页面已有 Admin 权限、locale、主题 token 和基础 UI 边界，但没有总览专用的状态数据、待办模型或窄屏导航状态。

## Goals / Non-Goals

**Goals:**

- 用一次权限过滤的总览读取返回待办、异常、最近活动和健康摘要，减少首页多接口瀑布请求。
- 让桌面侧栏、总览摘要和模块入口形成互补层级。
- 让窄屏导航通过可关闭的抽屉或折叠层工作，保留键盘和 coarse pointer 操作。
- 复用现有主题 token、locale 消息、Admin Host 和权限边界。
- 为空数据、部分失败、权限不足、加载和重试建立稳定状态契约。

**Non-Goals:**

- 不重建 Admin 业务模块页面，不修改业务写入接口和权限枚举。
- 不引入新的主题运行时、状态管理框架或图标库。
- 不把用户端导航、用户 profile 语言和 Admin 认证流程纳入本变更。
- 不在浏览器端根据权限猜测敏感计数，敏感数据必须由 Admin API 过滤。

## Decisions

### Use a permission-scoped overview read model

新增 User/Admin API 的只读 Admin overview 响应，由后端按当前 Admin session 权限组装可见摘要。响应按 `attention`、`health`、`recent` 和 `destinations` 组织，每项包含稳定 key、状态、可选计数、更新时间、摘要文案参数和受控目标路径。

这样可以把首页的多个模块读取收敛成一次请求，并让权限过滤、部分失败和字段脱敏由后端统一控制。直接在浏览器串行调用用户、账务、AI 和内容接口会产生请求瀑布，也容易把不应展示的计数短暂写入客户端状态。

### Keep the overview resilient to partial failure

总览接口返回顶层可用状态和每个摘要项的独立状态。一个业务域失败时，其他域仍可渲染。客户端将状态映射为共享的 loading、empty、error、unavailable 和 retry 组件，重试只重新请求总览数据并保留已成功的摘要。

### Separate desktop navigation from mobile navigation

桌面保留固定侧栏和当前项状态。总览页面不再复制完整侧栏目录，只显示高频、待处理和最近使用的入口。窄屏使用抽屉式导航，打开、关闭和当前项通过按钮、焦点管理和 `aria-expanded` 表达，导航打开时不会依赖固定高度的小滚动窗。

### Use stable destination metadata

API 返回的目标使用受控 Admin section key，由客户端通过现有 `localizedAdminHref` 生成当前 locale 的路径。客户端不直接信任服务端返回的任意 URL。无权限或下线模块只作为明确的不可用状态呈现，不生成可操作链接。

### Reuse existing design and message boundaries

状态颜色使用现有 `bg-card`、`text-foreground`、`text-muted-foreground`、`text-destructive`、border 和 focus token。新增文案进入 `admin` namespace 的 `zh-CN` 与 `en-US` catalog，日期和计数在页面 locale 边界格式化。reduced-motion 下保留状态层级和可感知反馈，移除非必要的进入动画。

### Keep source of truth in contracts and focused tests

Admin overview 请求和响应加入 OpenAPI 源契约，再生成 bundle 和 TypeScript 类型。前端先写失败测试覆盖权限过滤、部分失败、locale 目标、空状态、键盘抽屉和主题状态，再实现 API client、组件和页面。真实浏览器验收覆盖宽屏、窄屏、两种 locale、两套主题和未授权摘要。

## Risks / Trade-offs

- [Risk] 汇总接口需要跨模块读取，容易把业务规则集中到 Admin HTTP 层 → Mitigation 由各模块提供只读 usecase/port，overview usecase 只编排语义结果，不直接写 SQL 或跨表实现规则。
- [Risk] 某些模块数据延迟导致总览状态过时 → Mitigation 返回 `updatedAt` 和状态来源，页面提供刷新/重试并把摘要定位为运营提示而非账务事实源。
- [Risk] 抽屉导航引入焦点和滚动回归 → Mitigation 使用现有 Button、Dialog/Sheet 基础组件，增加键盘、Escape、焦点返回和 coarse pointer 测试。
- [Risk] 新状态文案在双语目录中缺键 → Mitigation 先更新两个 locale catalog，再运行消息 key、ICU placeholder 和页面专项测试。
- [Risk] 旧模块入口深链接受影响 → Mitigation 保持 section key、locale path 和权限过滤不变，总览只改变入口层级。

## Migration Plan

1. 先增加 overview OpenAPI schema、失败测试和 Admin usecase/port 契约。
2. 实现权限过滤的汇总读取、独立摘要状态和 API client。
3. 更新总览组件和消息目录，拆分桌面导航与窄屏抽屉。
4. 更新主题、可访问性、响应式和 locale 专项测试。
5. 在真实 Admin Host 验收无数据、部分失败、权限差异、两种 locale、亮暗主题和窄屏操作。
6. 运行聚焦检查和完整工程门禁。回滚时保留原模块路由和侧栏实现，移除总览读取入口即可，不需要数据库迁移。

## Open Questions

- 最近活动和健康摘要的首批数据源需要在实现任务开始时按现有 Admin API 能力确定，若某个模块没有稳定只读端点，该项先显示 unavailable，不阻塞其他摘要。
