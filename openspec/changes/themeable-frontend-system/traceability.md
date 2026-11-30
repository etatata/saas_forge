# Traceability

本文件把设计决策、能力规范、实施任务和页面入口串联起来，供评审和归档时核对范围完整性。

| 设计主题 | Spec | 主要任务 | 页面入口 |
| --- | --- | --- | --- |
| shadcn preset 与字体的构建期边界 | frontend-design-system | 1.1 | PUB-001、ADM-009 |
| 语义 token、明暗模式和品牌主题 | frontend-design-system | 1.2–1.4、6.1 | PUB-001、ADM-009 |
| 站点 scope、版本和发布生命周期 | site-design-config | 3.1–3.4、4.1–4.4 | PUB-001、ADM-009 |
| User/Admin API 与权限隔离 | site-design-config | 4.1–4.3、5.2、6.1 | PUB-001、ADM-009 |
| Landing template 静态注册表与回退 | landing-template-registry | 2.1、2.3、6.1 | PUB-001 |
| metadata、prerender、sitemap 和 `llms.txt` 一致性 | landing-template-registry、content-seo | 2.2、4.4、6.2 | PUB-001 |
| 后台预览、审计和回滚 | site-design-config、admin-console | 3.3、4.2、5.1–5.2、6.2 | ADM-009 |
| 页面映射、证据和交付门禁 | frontend-design-system、site-design-config、landing-template-registry | 5.3、6.3–6.4 | PUB-001、ADM-009 |
| 共享按钮、控件尺寸、触屏目标与字段反馈 | [frontend-design-system](specs/frontend-design-system/spec.md#requirement-button-hierarchy-and-selection) | 7.1–7.5 | ADM-010、ADM-FORM-SEARCH |

## Acceptance trace

- proposal.md 定义三个新能力和范围排除项，避免把构建期 preset、运行时主题、站点配置和模板注册表混为一个数据库字段。
- 每个新 capability 都有至少一个 `spec.md`，每个 Requirement 都包含可执行的 WHEN/THEN 场景。
- design.md 固定 shadcn 局部应用、`next-themes` 与 `data-theme` 分工、站点配置聚合发布、静态模板注册表、API surface 和迁移回滚边界。
- tasks.md 为每个实现任务指定验证方式，并要求单任务 Git commit、聚焦验证、契约生成和完整工程门禁证据。
- PUB-001 必须从真实公开路由验证模板解析、主题输出、metadata、prerender 和索引排除。
- ADM-009 必须从真实后台登录流程验证权限、CSRF、预览、发布、撤销、回滚和审计，不得只通过手工 URL 关闭任务。
- workspace scope 只有在已验证域名或公开站点映射提供解析上下文时才可启用，缺失上下文时使用 global scope 或安全回退。
