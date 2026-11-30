# Page Plan

| ID | 端 | 路由 | 页面或组件 | 适用范围 |
| --- | --- | --- | --- | --- |
| WDN-001 | 用户端 | `/[locale]/app` | 默认空间控制台入口 | 解析默认空间后进入 AI 目录 |
| WDN-002 | 用户端 | `/[locale]/app/ai`、`/[locale]/app/ai/runs` | AI 目录与运行入口 | 移除空间卡片，按默认空间 canonical 跳转 |
| WDN-003 | 用户端 | `/[locale]/app/credits`、`/[locale]/app/billing` | Credits 与账单入口 | 切换到默认空间的对应章节，保留查询参数和锚点 |
| WDN-004 | 用户端 | `/[locale]/app/workspaces/[wid]/settings` | 空间设置 | 唯一空间切换入口，更新默认空间偏好 |
| WDN-005 | 用户端 | `/[locale]/app/workspaces/[wid]/settings/team` | 团队与访问 | 保留直接路由和权限校验，移除导航入口 |
| WDN-006 | 用户端 | `/[locale]/login`、`/[locale]/oauth/callback`、`/[locale]/magic-link` | 认证完成跳转 | 无有效 `returnTo` 时进入默认空间 AI 目录 |
| WDN-007 | 用户端 | 受保护控制台布局 | `UserSidebar`、`DefaultWorkspaceEntry` | 工作区菜单使用默认空间。直接访问其他空间设置时，设置链接指向当前空间，账号与安全链接指向用户级页面 |

页面行为、权限、错误状态和认证边界以本变更的 specs 与现有用户端规范为准。图稿没有作为本变更的行为来源。
