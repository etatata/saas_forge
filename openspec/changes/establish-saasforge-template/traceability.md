# Traceability

本文件把设计决策、能力规范、实现任务和页面入口串联起来，帮助评审确认范围完整。

| 设计主题 | Spec | 主要任务 | 页面入口 |
| --- | --- | --- | --- |
| 清理历史模块并建立可部署基线 | platform-runtime | 1.1–1.7、2.1–2.6 | ADM-002、ADM-008 |
| 外部 SaaS starter 参考实现边界 | platform-runtime、identity-access、subscription-payment、credits-metering、ai-execution、content-seo、admin-console | 1.1、4.3–4.5、5.5、7.2、9.4 | — |
| 用户认证、空间和角色 | identity-access | 3.1–3.6 | AUTH-001–AUTH-004、APP-001、ADM-001 |
| 订阅、一次性购买和 webhook | subscription-payment | 4.1–4.3 | PUB-002、APP-002、ADM-005 |
| credits 账本和 AI 消耗 | credits-metering | 4.4–4.6 | APP-003、APP-005、ADM-006 |
| AI 能力目录、供应商和价格 | ai-catalog | 5.1–5.2、8.2 | APP-004、ADM-003、ADM-004 |
| AI 执行、队列和结果 | ai-execution | 5.3–5.7 | APP-004、APP-005、ADM-002 |
| 事务邮件和投递恢复 | notification-email | 6.1–6.2 | AUTH-002、AUTH-003、APP-005 |
| locale 路由和本地化格式 | internationalization | 6.3–6.5 | PUB-001–PUB-005、AUTH-001–AUTH-003 |
| CMS、发布和 SEO | content-seo | 7.1–7.2、8.4 | PUB-001、PUB-003–PUB-005、ADM-007 |
| 用户端页面和设计系统 | internationalization、content-seo、platform-runtime | 7.3–7.6 | PUB-*、AUTH-*、APP-* |
| 管理后台和审计 | admin-console | 8.1–8.6 | ADM-001–ADM-008 |

## Acceptance trace

- 需求范围由 proposal.md 的十个新能力覆盖。
- 可观察行为由各 capability 目录的 `spec.md` 维护，每个 Requirement 至少包含一个 Scenario。
- 技术取舍、删除边界、模块内 usecase 和迁移顺序由 design.md 维护。
- 实现顺序、任务级验证、提交要求和完整验收由 tasks.md 维护。
- 页面路由与组件入口由 page-plan.md 维护，避免页面映射散落在规范和任务中。
- 外部参考实现的采用、改写和排除边界由 design.md 维护，并由 1.1 与 9.4 复核其运行时依赖、数据模型和安全边界。
