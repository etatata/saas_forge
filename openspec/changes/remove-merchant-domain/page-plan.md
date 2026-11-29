# Page Plan

| ID | 端 | 路由 | 页面或组件 | 图稿文件 | 适用范围 |
| --- | --- | --- | --- | --- | --- |
| AUTH-006 | 用户端 | `/[locale]/register` | 可配置公开/邀请注册、邮箱验证和密码设置 | — | user-identity、user-surface |
| AUTH-005 | 用户端 | `/[locale]/join` | 邀请加入空间 | — | identity-access、workspace |
| APP-014 | 用户端 | `/[locale]/app` | 通用用户控制台入口 | — | user-surface |
| APP-006 | 用户端 | `/[locale]/app/account` | 个人账号与安全 | — | identity-access |
| APP-007 | 用户端 | `/[locale]/app/workspaces/[wid]/settings` | 空间设置 | — | workspace |
| APP-008 | 用户端 | `/[locale]/app/workspaces/[wid]/settings/team` | 团队成员与邀请 | — | workspace、identity-access |
| APP-009 | 用户端 | `/[locale]/app/workspaces/[wid]/billing` | 空间订阅与用量 | — | subscription-payment、credits-metering |
| APP-010 | 用户端 | `/[locale]/app/workspaces/[wid]/notifications` | 空间通知 | — | notification-email |
| APP-011 | 用户端 | `/[locale]/app/workspaces/[wid]/credits` | Credits 余额与流水 | — | credits-metering |
| APP-012 | 用户端 | `/[locale]/app/workspaces/[wid]/ai` | Provider-neutral AI catalog | — | ai-catalog、ai-execution |
| APP-013 | 用户端 | `/[locale]/app/workspaces/[wid]/ai/runs` | AI runs 状态 | — | ai-execution、credits-metering |
| ADM-001 | Admin | `/admin` | 唯一后台入口与通用导航 | — | user-admin-management |
| ADM-002 | Admin | `/admin/users` | 用户与 workspace 管理 | — | user-admin-management |
| ADM-003 | Admin | `/admin/capabilities` | 通用 AI 能力、模型、provider 和价格配置 | — | user-admin-management、ai-catalog |
| RET-001 | 用户端/Admin | `/[locale]/app/**/video-tasks`、`/admin/video-tasks` | 视频任务页面退役 | — | user-surface、user-admin-management |
| RET-002 | 用户端/Admin | `/[locale]/app/**/marketing`、`/admin/skills/**` | 营销计划和视频技能垂直入口退役 | — | user-surface、user-admin-management |
| RET-003 | 用户端/Admin | `/[locale]/app/**/storyboard`、`/admin/**/storyboard` | 分镜、镜头和关键帧页面退役 | — | user-surface、user-admin-management |
| RET-004 | 用户端/Admin | `/[locale]/app/**/works`、`/admin/**/works` | 作品复核和作品详情页面退役 | — | user-surface、user-admin-management |
| RET-005 | Admin | `/admin/system-assets` | 垂直系统媒体资产页面退役 | — | user-admin-management |

页面行为、权限、错误码和状态机以本变更 specs 与现有领域 spec 为准。图稿文件为 `—` 的条目沿用现有基础 UI，不新增独立视觉资产。旧 `(merchant)` 路由和 RET 条目不再作为新页面入口。
