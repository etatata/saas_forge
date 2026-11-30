# Proposal

## Why

当前仓库包含面向单一业务的认证、空间、支付、credits、异步任务、文件存储和后台实现，缺少可以被多个产品复用的通用 SaaS 契约。SaaSForge 需要把这些基础能力整理成干净的多租户模板，并补齐订阅、OAuth、魔法链接、AI 供应商、AI 价格、CMS、SEO 和国际化能力。

## What Changes

- 建立 SaaSForge 的用户认证、OAuth、魔法链接、空间成员和角色权限。基础注册使用已投递、未使用且与邮箱绑定的 bootstrap 或 workspace invitation。
- 建立订阅计划、试用、周期变更、一次性购买、支付订单、退款、发票摘要和 webhook 幂等处理。
- 建立统一支付 provider 能力、订阅与一次性 checkout、支付事件幂等处理和订阅状态重新拉取。
- 建立 credits 账户、追加账本、预占、结算、释放、退款回收和人工调整。
- 建立 AI 能力目录、模型、供应商、路由、价格版本和成本快照。
- 接入 OpenRouter、Replicate 和 fal.ai，统一同步、异步、队列、webhook、轮询、取消和结果未知状态。
- 建立本地化邮件模板、邮件 outbox、投递重试和投递回执。
- 建立 `zh-CN` 与 `en-US` 的 `/[locale]` 路由、语言资源和本地化目录内容。
- 建立落地页与公开 SEO 能力，包括 metadata、sitemap、robots、canonical、hreflang 和 JSON-LD。后台分别管理博客和产品文档，支持创建、编辑、预览、审核与发布，每种语言只保存一份当前内容。
- 为公开内容增加 prerender、`llms.txt` 和文档与博客内容边界，确保草稿、私有页面和后台路由不进入公开索引。
- 建立独立 User API、独立 Admin API、Go Worker、PostgreSQL、River、R2 和 Docker 运行边界。
- 使用模块内 `usecase` 组织跨领域流程，不新增全局 `backend/internal/application`。
- 按 feature vertical 组织前后端能力、API 和页面归属，补充 Playwright E2E 与 clean-checkout 开发者 onboarding。
- 将 Open SaaS 等外部 SaaS starter 作为参考实现进行评估，只吸收 feature-vertical 组织、支付适配器、webhook 幂等、订阅状态同步、SEO/prerender、JSON-LD、`llms.txt`、预签名上传、Playwright 和文档 onboarding 模式。SaaSForge 核心继续由既定的 Next.js、Gin、Go Worker、SQL/River、R2、workspace 权限和 AI catalog/execution 规范定义。
- **BREAKING** 删除与通用 SaaS 无关的店映业务模块、历史 merchant 入口、专属契约、测试夹具和旧迁移，重新建立 SaaSForge 的迁移基线。

## Capabilities

### New Capabilities

- `identity-access`: 用户认证、OAuth、魔法链接、会话、空间成员和角色权限。
- `subscription-payment`: 订阅、一次性商品、支付订单、退款、发票摘要和 webhook。
- `credits-metering`: credits 账户、追加账本、预占、结算、释放和退款回收。
- `ai-catalog`: AI 能力、能力版本、模型、供应商、路由和价格版本。
- `ai-execution`: AI 运行、ProviderAdapter、attempt、webhook、轮询、结果、成本和恢复。
- `notification-email`: 本地化事务邮件、outbox、投递重试、回执和通知状态。
- `internationalization`: locale 路由、语言资源、本地化字段、日期和货币格式化。
- `content-seo`: 落地页、博客与产品文档的内容管理、公开发布、SEO metadata、sitemap、robots 和结构化数据。
- `admin-console`: Admin API、后台会话、运营配置、审计、供应商、价格、退款和内容发布。
- `platform-runtime`: Gin API、Worker、PostgreSQL migration、River、R2、Docker、配置和基础可观测性。

### Modified Capabilities

无。当前仓库没有可复用的主规范文件，本变更建立新的能力规范集合。

## Impact

- 前端迁移到 `apps/web`，使用 Next.js App Router、TypeScript、shadcn/ui 和 Tailwind CSS 4。
- 后端使用 Gin User API、Gin Admin API 和独立 Go Worker。
- PostgreSQL 使用新的 SaaSForge migration 基线，旧业务迁移不进入新基线。
- OpenAPI 源契约、生成的 TypeScript Client、Docker 配置、R2 文件前缀和 River job 定义需要同步更新。
- 外部参考实现评估只更新设计决策、追溯关系和验收复核，不新增 Wasp、Prisma、PgBoss、单用户 `isAdmin`/可变 `credits` 模型、AWS S3 或 OpenAI demo 运行时依赖。
- S3 预签名上传需求转译为 R2 对象存储的上传意图、短期签名 URL、完成校验和过期清理流程；Astro 文档站只作为内容边界参考，当前变更不引入第二套前端运行时。
- 身份能力的完整验收包含 OAuth HTTP 回调、魔法链接生产接线、邀请注册、邮件 outbox 和 User/Admin 会话受众隔离，不把低层 usecase 或占位路由单独视为完成。
- 需要配置 OAuth、支付、AI 供应商、SMTP、R2 和 PostgreSQL 的服务端凭据引用。
- 删除历史业务模块会影响旧路由、旧 API 契约、旧测试和旧部署入口。删除前需要完成引用盘点和可恢复 Git 提交。
