# Page plan

本变更将页面路径统一为首段 locale。route group 不进入最终 URL，Admin 页面统一位于 `/{locale}/admin/**`，User API 和 Admin API 继续使用无 locale 的 `/api/v1/**` 路径。

| 稳定标识 | 端 | canonical 路由 | 迁移入口 | 适用范围 |
| --- | --- | --- | --- | --- |
| ROUTE-PUBLIC | 公开站点 | `/{locale}/`, `/{locale}/blog/**`, `/{locale}/docs/**`, `/{locale}/pricing` | 无 | 公开内容和站点导航 |
| ROUTE-USER | 用户端 | `/{locale}/app/**` | 无 | User session、workspace 和用户导航 |
| ROUTE-ADMIN-AUTH | 后台认证 | `/{locale}/admin/login`, `/{locale}/admin/activate`, `/{locale}/admin/verify-email`, `/{locale}/admin/reset-password` | `/admin/**` 返回 308 | Admin session、MFA 和认证回跳 |
| ROUTE-ADMIN-CONSOLE | 后台控制台 | `/{locale}/admin`, `/{locale}/admin/users`, `/{locale}/admin/providers`, `/{locale}/admin/ai-calls/**` 等 | `/admin/{locale}/**` 返回 308 | Admin 权限、导航和资源详情 |
| ROUTE-API | API | `/api/v1/**`, `/api/v1/admin/**` | 不参与页面 locale 重定向 | User API、Admin API 和 OAuth callback |

页面图稿沿用 `docs/design/` 中现有设计素材。本变更只调整路由映射、语言边界、认证回跳和 metadata，不复制图稿。
