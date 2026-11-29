# Traceability

| 能力 | 规范 | 任务 | 验收 |
| --- | --- | --- | --- |
| 用户身份与数据 | user-identity | 2.1、2.2 | canonical migration、会话失效、User API、身份隔离 |
| 用户端入口 | user-surface | 3.1、3.2、3.3 | locale 页面、旧路径 404、配置和文案清零 |
| Admin 用户管理 | user-admin-management | 2.3 | user.read/user.manage、/admin/users、MFA 和审计 |
| 契约生成 | user-identity、user-admin-management | 1.2、4.1 | OpenAPI bundle、TypeScript client、重复入口清理 |
