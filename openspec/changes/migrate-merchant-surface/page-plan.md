# Page Plan

| ID | 端 | 路由 | 页面或组件 | 适用范围 |
| --- | --- | --- | --- | --- |
| AUTH-005 | 用户端 | `/[locale]/join` | 邀请加入空间 | identity-access、workspace |
| APP-006 | 用户端 | `/[locale]/app/account` | 个人账号与安全 | identity-access |
| APP-007 | 用户端 | `/[locale]/app/workspaces/[wid]/settings` | 空间设置 | workspace |
| APP-008 | 用户端 | `/[locale]/app/workspaces/[wid]/settings/team` | 团队成员与邀请 | workspace、identity-access |
| APP-009 | 用户端 | `/[locale]/app/workspaces/[wid]/billing` | 空间订阅与用量 | subscription-payment、credits-metering |
| APP-010 | 用户端 | `/[locale]/app/workspaces/[wid]/notifications` | 空间通知 | notification-email |
| APP-011 | 用户端 | `/[locale]/app/workspaces/[wid]/credits` | Credits 余额与流水 | credits-metering |
| APP-012 | 用户端 | `/[locale]/app/workspaces/[wid]/ai` | AI catalog | ai-catalog、ai-execution |
| APP-013 | 用户端 | `/[locale]/app/workspaces/[wid]/ai/runs` | AI runs 状态 | ai-execution、credits-metering |

页面行为、权限、错误码和状态机以本变更 specs 与现有领域 spec 为准。旧 `(merchant)` 路由不再作为新页面入口。
