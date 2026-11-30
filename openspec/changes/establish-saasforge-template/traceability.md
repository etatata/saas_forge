# Traceability

本文件把设计决策、能力规范、实现任务和页面入口串联起来，帮助评审确认范围完整。

| 设计主题 | Spec | 主要任务 | 页面入口 |
| --- | --- | --- | --- |
| 清理历史模块并建立可部署基线 | platform-runtime | 1.1–1.7、2.1–2.6 | ADM-002、ADM-008 |
| 外部 SaaS starter 参考实现边界 | platform-runtime、identity-access、subscription-payment、credits-metering、ai-execution、content-seo、admin-console | 1.1、4.3–4.5、5.5、7.2、9.4 | — |
| Feature vertical 与模块依赖边界 | platform-runtime | 1.1、1.6、9.4 | — |
| 用户认证、空间和角色 | identity-access | 3.1–3.6 | AUTH-001–AUTH-004、APP-001、ADM-001 |
| 基础认证与会话边界 | identity-access、notification-email、admin-console | 3.1–3.6、6.1–6.2、8.1、9.2–9.4 | AUTH-001–AUTH-004、ADM-001 |
| 订阅、一次性购买和 webhook | subscription-payment | 4.1–4.3 | PUB-002、APP-002、ADM-005 |
| 支付 provider、checkout 与订阅状态重新拉取 | subscription-payment | 4.1–4.3、4.7–4.8、9.2–9.4 | PUB-002、APP-002、ADM-005 |
| credits 账本和 AI 消耗 | credits-metering | 4.4–4.6 | APP-003、APP-005、ADM-006 |
| AI 能力目录、供应商和价格 | ai-catalog | 5.1–5.2、8.2 | APP-004、ADM-003、ADM-004 |
| AI 执行、队列和结果 | ai-execution | 5.3–5.7 | APP-004、APP-005、ADM-002 |
| R2 预签名上传与对象生命周期 | platform-runtime | 2.4、9.2–9.4 | — |
| 事务邮件和投递恢复 | notification-email | 6.1–6.2 | AUTH-002、AUTH-003、APP-005 |
| locale 路由和本地化格式 | internationalization | 6.3–6.5 | PUB-001–PUB-005、AUTH-001–AUTH-003 |
| CMS、发布和 SEO | content-seo | 7.1–7.2、8.4 | PUB-001、PUB-003–PUB-005、ADM-007 |
| 公开 prerender、`llms.txt` 与文档博客边界 | content-seo | 7.2、7.7、9.2–9.4 | PUB-001–PUB-006 |
| 博客和产品文档单版本创建、编辑、审核、发布与下线 | content-seo、admin-console、internationalization | 7.8–7.12 | ADM-009–ADM-010、PUB-003–PUB-004、PUB-006–PUB-008 |
| 用户端页面和设计系统 | internationalization、content-seo、platform-runtime | 7.3–7.6 | PUB-*、AUTH-*、APP-* |
| 管理后台和审计 | admin-console | 8.1–8.6 | ADM-001–ADM-008 |
| Playwright E2E 与开发者 onboarding | platform-runtime、subscription-payment、content-seo | 2.6、9.2–9.4 | — |

## Acceptance trace

- 需求范围由 proposal.md 的十个新能力覆盖。
- 可观察行为由各 capability 目录的 `spec.md` 维护，每个 Requirement 至少包含一个 Scenario。
- 技术取舍、删除边界、模块内 usecase 和迁移顺序由 design.md 维护。
- 实现顺序、任务级验证、提交要求和完整验收由 tasks.md 维护。
- 页面路由与组件入口由 page-plan.md 维护，避免页面映射散落在规范和任务中。
- 外部参考实现的采用、改写和排除边界由 design.md 维护，并由 1.1 与 9.4 复核其运行时依赖、数据模型和安全边界。
- 身份认证的 invitation、OAuth、magic link、outbox 与双会话边界必须以真实 API 入口和 E2E 证据确认，低层 usecase 或占位路由不能单独关闭任务。
- 支付 provider、checkout、webhook 幂等和订阅状态重新拉取必须同时具备 capability spec、API 入口、任务验证和 Playwright 证据。
- R2 预签名上传必须追溯到上传意图、完成校验、对象隔离和过期清理，不能只以签名访问能力关闭任务。
- prerender、`llms.txt`、sitemap 和文档博客边界必须只读取已发布内容，并在 page-plan.md 和 E2E 验收中保持一致。
- clean-checkout onboarding、Playwright 配置、测试依赖和失败证据必须在 2.6 与 9.2–9.4 中闭环。
