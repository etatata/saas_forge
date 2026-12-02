# Page Plan

本文件维护本变更涉及的页面、组件、路由和实现范围。行为、权限、状态和验收以对应 spec 与 tasks 为准。页面沿用现有 Admin 主题与基础组件，视觉调整以 `design.md` 的决策和真实页面验收为准。

| ID | 端 | 路由 | 页面或组件 | 图稿或来源 | 适用范围 |
| --- | --- | --- | --- | --- | --- |
| ADM-OV-001 | 后台 | `/[locale]/admin` | Admin 运营总览、待办、健康、最近活动和高频入口 | 当前 Admin 页面审查基线 | `admin/admin-overview` |
| ADM-OV-002 | 后台 | `/[locale]/admin/**` | AdminShell 桌面侧栏与窄屏抽屉导航 | 当前 Admin 页面导航实现 | `admin/admin-overview` |

## Implementation notes

- `AdminOverview` 通过一次 overview 读取展示状态摘要和受控模块入口，模块路径由 `localizedAdminHref` 生成。
- `AdminShell` 在桌面使用固定侧栏，在窄屏使用带 Escape、焦点返回和 `aria-expanded` 的抽屉导航。
- 页面使用 `apps/web/messages/en-US.json` 与 `apps/web/messages/zh-CN.json` 的 `admin.overview` 和 `admin.navigation` 文案。

## UI rules

- Admin 页面继续使用独立权限门禁和 Admin 导航，不接入用户端导航。
- 总览入口必须从真实 Admin 登录流程可发现，section key 由权限过滤的 API 返回，locale 路径由客户端统一生成。
- 页面状态、键盘操作、响应式断点、主题和 reduced-motion 行为由 `admin/admin-overview` spec 与实施任务维护。
