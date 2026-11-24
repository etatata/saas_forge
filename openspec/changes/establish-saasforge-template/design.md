# Design

## Context

SaaSForge 是面向通用产品的 SaaS 开发模板。当前仓库已经具备部分身份、空间、支付、credits、异步任务、对象存储和后台基础，但代码边界仍带有单一业务的模块、路由、契约、测试夹具和迁移历史。本变更把仓库整理为可从空库部署的 SaaSForge 基线，并补齐用户认证、订阅支付、AI 能力、credits、邮件、国际化、CMS、SEO 和运营后台。

运行时由 Next.js 用户端、Gin User API、Gin Admin API、Go Worker、PostgreSQL、River、Cloudflare R2 和 Docker 组成。用户端与后台端共享基础 UI 组件体系，优先使用 shadcn/ui 和 Tailwind CSS 4。用户 API 和后台 API 分别拥有路由、会话受众和权限中间件。

## Goals / Non-Goals

**Goals:**

- 建立可从空库启动的多租户 SaaS 基线，明确用户、空间、后台和任务边界。
- 统一邮箱、Google、GitHub、魔法链接、会话和角色权限流程。
- 用事务语义覆盖订阅、一次性购买、webhook、退款、credits 账本和 AI 消耗。
- 用统一 AI 能力目录和 ProviderAdapter 接入 OpenRouter、Replicate、fal.ai，并支持后台切换路由。
- 提供 `zh-CN` 与 `en-US` 的 `/[locale]` 路由，覆盖页面、邮件、内容和格式化。
- 提供事务邮件 outbox、CMS、SEO、管理后台、River 任务恢复、R2 隔离和基础可观测性。

**Non-Goals:**

- 本变更不保留店映业务的商品、媒体、创作、工作流和商家入口。
- 本变更不引入新的全局 `backend/internal/application` 编排层。
- 本变更不在首版提供多主数据库、跨云对象存储复制或复杂数据仓库。
- 本变更不承诺任意供应商的模型能力完全一致，差异由能力约束和适配器错误码表达。

## Decisions

### Clean SaaSForge baseline

采用当前仓库的可复用技术基础进行清理和重建。与通用 SaaS 无关的历史模块、merchant 路由、专属 OpenAPI 契约、测试夹具和旧迁移从 SaaSForge 基线删除。删除前完成引用盘点并创建可恢复 Git 提交。文档、设计素材、失败记录和验证证据继续保留，便于追溯决策与迁移结果。

### Module-owned use cases

跨领域流程由拥有主要业务不变量的模块内 `usecase` 编排。身份模块编排登录与会话，订阅模块编排支付与订阅状态，credits 模块编排预占与结算，AI 执行模块编排供应商调用、队列和消耗，内容模块编排发布与 SEO。`bootstrap` 只负责依赖组装、配置和进程启动，不承载业务规则。模块之间通过显式接口、领域事件和只读查询协作。

### Process and transport boundaries

User API 与 Admin API 使用独立的 Gin 路由树、会话受众和权限中间件。User API 负责用户、空间、订阅、credits、AI 运行、内容读取和文件授权。Admin API 负责供应商、能力价格、退款、credits 调整、内容发布、审计和运行配置。Go Worker 只消费 River 任务并调用模块用例。HTTP 层负责解码、错误映射、来源和 CSRF 适配，领域包不直接依赖 Gin。

### External SaaS starter reference boundary

Open SaaS 作为外部参考实现进入设计评估。它的 feature-vertical 组织、支付适配器、webhook 事件去重、从支付方重新同步订阅状态、SEO/prerender、JSON-LD、`llms.txt`、预签名对象上传、Playwright 测试和文档 onboarding 模式可转译到 SaaSForge。参考资料包括 [Open SaaS 仓库](https://github.com/wasp-lang/open-saas)、[Guided Tour](https://docs.opensaas.sh/start/guided-tour/) 和 [Payment Integrations](https://docs.opensaas.sh/guides/payment-integrations/)。

SaaSForge 将这些模式分别落到 Next.js、Gin User API、Gin Admin API、Go Worker、SQL/River、R2、OpenAPI 和模块内 `usecase`。Wasp 生成运行时、Prisma schema、PgBoss、单用户 `isAdmin` 权限、可变 `credits` 字段、AWS S3 绑定和 OpenAI demo 保留在参考资料范围，不进入核心实现。支付、credits、AI 执行、身份空间和后台边界继续以本变更的 capability spec 为准。

### PostgreSQL and migrations

使用 pgx 与 sqlc 维护带类型的查询和结果。表按模块归属，跨域读取通过模块查询接口或只读 SQL 完成。订阅、支付、credits、AI 运行和 outbox 的状态变更使用数据库事务与幂等键。迁移目录从 SaaSForge 空库基线开始，使用有序版本、唯一约束、外键和检查约束。迁移检查与应用启动分离，Worker 或 API 启动不隐式执行迁移。

### Payment and credits consistency

支付 webhook 以供应商事件 ID 去重，先保存原始事件摘要，再在事务内更新订单或订阅并产生业务事件。credits 使用追加账本作为事实来源，账户余额通过可重算投影或事务内更新维护。AI 运行先预占 credits，成功后结算实际消耗，失败或取消后释放，退款通过反向账本记录完成。人工调整必须带原因和后台审计事件。

### AI catalog and provider adapters

AI 能力目录保存能力、模型、供应商、路由、价格版本、输入约束和输出类型。运行时根据空间配置、能力可用性、价格版本和后台路由选择 ProviderAdapter。OpenRouter 主要承载文本与多模型路由，Replicate 和 fal.ai 承载图像、音频和视频等异步任务。适配器统一返回外部请求 ID、状态、输出引用、成本快照和可分类错误。webhook 与轮询都通过幂等状态机更新 AI 运行。

### Web, i18n and content

Next.js App Router 使用 `/[locale]` 作为公开和用户页面前缀。语言资源按命名空间维护，服务端根据 URL、用户偏好和默认语言解析 locale。产品名称、能力描述、计划名称和 CMS 内容保存本地化字段。页面元数据、canonical、hreflang、JSON-LD、sitemap 和 robots 从发布内容生成。shadcn/ui 作为组件基线，Tailwind CSS 4 负责主题 token、布局和响应式样式。

### Email and asynchronous work

事务邮件先写入 outbox，再由 River Worker 投递。邮件模板按事件和 locale 版本化，欢迎邮件、收据、密码重置、魔法链接、支付失败和 AI 任务通知都使用相同投递模型。任务包含幂等键、租约、有限重试和失败分类。不可重试失败进入可供后台处置的状态，避免无限重试。

### R2 and observability

R2 对象 key 包含空间、用途和版本，私有对象只通过短期签名地址访问。项目资料、尽调文件、AI 输出、数据库备份和 WAL 归档使用独立前缀和权限。API、Admin API 和 Worker 输出结构化日志、request ID、trace ID 和基础指标，并对 Cookie、密码、供应商密钥和完整外部响应脱敏。

## Risks / Trade-offs

- [Risk] 删除历史模块会使旧路由和旧契约无法继续部署。→ [Mitigation] 在删除前提交可恢复快照，保留文档与证据，并在迁移说明中记录删除范围。
- [Risk] 模块内用例可能出现重复的跨域流程。→ [Mitigation] 以领域不变量确定单一编排主责，跨模块调用只通过显式端口和事件完成。
- [Risk] 多供应商能力、状态和错误语义存在差异。→ [Mitigation] ProviderAdapter 固定生命周期和错误分类，保留供应商原始 ID 与成本快照。
- [Risk] webhook、Worker 重试和外部调用可能产生重复副作用。→ [Mitigation] 使用事件 ID、业务幂等键、状态机和可重试边界，外部调用前后保存 attempt。
- [Risk] 本地化内容和 SEO 页面可能出现缺失翻译。→ [Mitigation] 发布检查要求默认语言完整，缺失 locale 使用稳定回退并在后台显示校验结果。
- [Risk] 删除旧迁移后环境基线不一致。→ [Mitigation] 在临时空库执行全量迁移和回滚检查，生成 schema 摘要并将数据库检查纳入验收任务。
- [Risk] 外部 starter 的开箱即用模式可能把 Wasp、Prisma、PgBoss 或单用户权限假设带入 SaaSForge。→ [Mitigation] 在 design.md 和 traceability.md 固定采用、改写、排除清单，9.4 在最终复核时检查依赖、数据模型和服务边界。
- [Risk] Open SaaS 曾披露通用用户更新操作允许修改 `isAdmin` 和 `subscriptionPlan` 的安全漏洞。→ [Mitigation] SaaSForge 的身份和后台操作使用字段级输入约束、独立会话受众、step-up 和权限回归测试，不复用通用 User 更新入口。[Security Incident](https://docs.opensaas.sh/blog/authors/martin/)

## Migration Plan

1. 对当前工作区完成引用盘点，确认与 SaaSForge 无关的模块、路由、契约、测试夹具和迁移集合。
2. 创建独立 Git 提交保存删除前快照，确保可以恢复历史文件和提交。
3. 删除历史业务实现与旧入口，重建 `apps/web`、User API、Admin API 和 Worker 的最小装配骨架。
4. 建立新的 PostgreSQL migration 基线，按模块创建表、索引、约束和 River 所需结构。
5. 按 tasks.md 的顺序实现能力、契约、前端页面和后台页面，每个可交付任务独立提交并运行聚焦验证。
6. 完成所有任务后，在稳定基线上运行一次完整 `pnpm check`、契约生成检查、迁移检查和进程 smoke。
7. 发布前只启用已验证的 OAuth、支付、SMTP、AI 供应商和 R2 配置，并通过后台审计确认路由和价格版本。

