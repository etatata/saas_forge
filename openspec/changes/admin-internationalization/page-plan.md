# Page Plan

本文件维护后台多语言变更涉及的页面、canonical 路由、旧入口和能力映射。页面行为、权限和验收以本变更的 spec 与 tasks 为准。

| ID | 端 | Canonical 路由 | 页面或组件 | 适用范围 |
| --- | --- | --- | --- | --- |
| ADM-I18N-001 | 后台认证 | `/admin/[locale]/login` | Admin 登录与 MFA | admin/internationalization、admin-console、identity-access |
| ADM-I18N-002 | 后台认证 | `/admin/[locale]/activate` | Admin 激活与 MFA 绑定 | admin/internationalization、admin-console、identity-access |
| ADM-I18N-003 | 后台认证 | `/admin/[locale]/reset-password` | Admin 密码重置 | admin/internationalization、admin-console、identity-access |
| ADM-I18N-004 | 后台认证 | `/admin/[locale]/verify-email` | Admin 邮箱验证 | admin/internationalization、admin-console、identity-access |
| ADM-I18N-005 | 后台控制台 | `/admin/[locale]` | 运营概览与权限导航 | admin/internationalization、admin-console、platform-runtime |
| ADM-I18N-006 | 后台控制台 | `/admin/[locale]/workspaces` | 用户空间管理 | admin/internationalization、user-admin-management |
| ADM-I18N-007 | 后台控制台 | `/admin/[locale]/users` | 用户账号管理 | admin/internationalization、user-admin-management |
| ADM-I18N-008 | 后台控制台 | `/admin/[locale]/admins` | Admin 账号管理 | admin/internationalization、admin-console |
| ADM-I18N-009 | 后台控制台 | `/admin/[locale]/capabilities` | AI 能力管理 | admin/internationalization、ai-catalog |
| ADM-I18N-010 | 后台控制台 | `/admin/[locale]/providers` | AI 供应商管理 | admin/internationalization、ai-catalog |
| ADM-I18N-011 | 后台控制台 | `/admin/[locale]/operating-parameters` | 运营参数 | admin/internationalization、admin-console |
| ADM-I18N-012 | 后台控制台 | `/admin/[locale]/platform-config` | 平台配置 | admin/internationalization、platform-runtime |
| ADM-I18N-013 | 后台控制台 | `/admin/[locale]/templates` | 内容模板管理 | admin/internationalization、content-seo |
| ADM-I18N-014 | 后台控制台 | `/admin/[locale]/design` | 站点设计配置 | admin/internationalization、frontend-design-system |
| ADM-I18N-015 | 后台控制台 | `/admin/[locale]/explore-content` | 内容探索 | admin/internationalization、content-seo |
| ADM-I18N-016 | 后台控制台 | `/admin/[locale]/credit-adjustments` | Credits 发放与调整 | admin/internationalization、credits-metering |
| ADM-I18N-017 | 后台控制台 | `/admin/[locale]/orders` | 支付订单 | admin/internationalization、subscription-payment |
| ADM-I18N-018 | 后台控制台 | `/admin/[locale]/refunds` | 退款处理 | admin/internationalization、subscription-payment |
| ADM-I18N-019 | 后台控制台 | `/admin/[locale]/model-costs` | 模型成本 | admin/internationalization、ai-catalog |
| ADM-I18N-020 | 后台控制台 | `/admin/[locale]/ai-calls` | AI 调用列表 | admin/internationalization、ai-execution |
| ADM-I18N-021 | 后台控制台 | `/admin/[locale]/ai-calls/[id]` | AI 调用详情与成本 | admin/internationalization、ai-execution |
| ADM-I18N-022 | 后台控制台 | `/admin/[locale]/tickets` | 运营工单 | admin/internationalization、admin-console |
| ADM-I18N-023 | 兼容入口 | `/admin/**` | 默认语言 308 跳转 | admin/internationalization |

## UI rules

- 后台和用户端使用独立导航、locale provider、session audience 和权限门禁。
- 页面 canonical URL 使用 `/admin/[locale]/...`，旧 `/admin/**` 只作为安全兼容跳转。
- Admin API `/api/v1/admin/**` 不增加 locale 段。
- 后台页面使用 noindex，不进入用户端导航、公开 sitemap 或公开 SEO 内容。
- 页面中的业务字段、错误码和状态机由对应能力规范维护，语言目录只维护展示文本和格式化规则。
