# Traceability

| 能力 | 规范 | 任务 | 验收 | 证据 |
| --- | --- | --- | --- | --- |
| 用户身份与数据 | user-identity | 2.1、2.2 | canonical migration、会话失效、User API、身份隔离 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| 用户端入口 | user-surface | 3.1、3.2、3.3 | locale 页面、旧路径 404、配置和文案清零 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| Admin 用户管理 | user-admin-management | 2.3 | user.read/user.manage、/admin/users、MFA 和审计 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| 契约生成 | user-identity、user-admin-management | 1.2、4.1 | OpenAPI bundle、TypeScript client、重复入口清理 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| 注册策略与 onboarding | user-identity | 5.1、5.2 | open/invite 模式、邮箱验证、幂等、workspace 初始化和未验证登录拒绝 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| 通用用户端与公开页面 | user-surface | 5.1、5.3、5.5 | page-plan、垂直入口退役、配置驱动品牌/定价/locale/SEO | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| 通用 Admin 能力边界 | user-admin-management | 5.3、5.4 | 单一 `/admin` 路由、垂直能力移除、provider-neutral catalog | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
| Active source 清零 | user-identity、user-surface、user-admin-management | 5.4、5.6 | 关键词扫描、历史证据排除、契约生成新鲜度和完整门禁 | [通用 SaaS 验证记录](../../../docs/development/evidence/2026-11-29-remove-merchant-domain-generic-saas.md) |
