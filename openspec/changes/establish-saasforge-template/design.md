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

### Feature vertical boundaries

前后端按 feature vertical 维护能力归属。后端 feature 包拥有领域模型、usecase、store 和 ports，User API、Admin API 与 Worker 只负责传输或任务入口。前端路由和业务组件按 feature 归属，基础 shadcn/ui 组件继续集中维护。跨 feature 只能通过显式端口、领域事件或只读查询协作，禁止 handler、页面或 Worker 直接调用其他 feature 的 store、SQL 和供应商 SDK。1.6 与 9.4 通过目录、依赖边界和导入检查验收该约束。

### Process and transport boundaries

User API 与 Admin API 使用独立的 Gin 路由树、会话受众和权限中间件。User API 负责用户、空间、订阅、credits、AI 运行、内容读取和文件授权。Admin API 负责供应商、能力价格、退款、credits 调整、内容发布、审计和运行配置。Go Worker 只消费 River 任务并调用模块用例。HTTP 层负责解码、错误映射、来源和 CSRF 适配，领域包不直接依赖 Gin。

### External SaaS starter reference boundary

Open SaaS 作为外部参考实现进入设计评估。它的 feature-vertical 组织、支付适配器、webhook 事件去重、从支付方重新同步订阅状态、SEO/prerender、JSON-LD、`llms.txt`、预签名对象上传、Playwright 测试和文档 onboarding 模式可转译到 SaaSForge。参考资料包括 [Open SaaS 仓库](https://github.com/wasp-lang/open-saas)、[Guided Tour](https://docs.opensaas.sh/start/guided-tour/) 和 [Payment Integrations](https://docs.opensaas.sh/guides/payment-integrations/)。

SaaSForge 将这些模式分别落到 Next.js、Gin User API、Gin Admin API、Go Worker、SQL/River、R2、OpenAPI 和模块内 `usecase`。Wasp 生成运行时、Prisma schema、PgBoss、单用户 `isAdmin` 权限、可变 `credits` 字段、AWS S3 绑定和 OpenAI demo 保留在参考资料范围，不进入核心实现。支付、credits、AI 执行、身份空间和后台边界继续以本变更的 capability spec 为准。

Astro 的文档与博客分离模式转译为内容类型、导航和索引边界分离。当前公开站继续使用 Next.js App Router，博客、产品文档和 `llms.txt` 使用独立内容类型与发布规则。独立 Astro docs app、独立部署和跨站域名属于后续独立变更，不能隐式加入本变更。

### Identity and authentication boundary

SaaSForge 将 identity 作为拥有用户、认证凭据、token、会话、OAuth provider identity 和空间成员关系的独立领域。Open SaaS/Wasp 的 `Auth`、`AuthIdentity`、`Session` 和自动生成 AuthUI 只用于参考认证流程与用户体验。Wasp 文档说明这些实体由框架管理，并限制一个用户绑定多个 auth identities；SaaSForge 需要把 Google/GitHub 账号绑定作为可持久化的领域关系维护。[Wasp Auth entities](https://wasp.sh/docs/features/auth/entities)

基础注册必须使用已投递、未使用且与邮箱绑定的 bootstrap 或 workspace invitation。邮箱验证、密码重置和魔法链接通过 token 哈希、单次消费、有效期和 notification outbox 接入。User API 与 Admin API 使用不同的会话受众和 Cookie，所有写请求经过来源与 CSRF 校验，高风险操作使用 step-up 并写入审计。博客和产品文档的直接发布按内容发布规范免除新鲜会话校验，但仍保留后台会话、权限、来源、CSRF 和审计检查。OAuth state、PKCE、回调白名单、一次性授权码和 provider identity 持久化由 identity usecase 与 HTTP API 共同完成。

### PostgreSQL and migrations

使用 pgx 与 sqlc 维护带类型的查询和结果。表按模块归属，跨域读取通过模块查询接口或只读 SQL 完成。订阅、支付、credits、AI 运行和 outbox 的状态变更使用数据库事务与幂等键。迁移目录从 SaaSForge 空库基线开始，使用有序版本、唯一约束、外键和检查约束。迁移检查与应用启动分离，Worker 或 API 启动不隐式执行迁移。

### Payment and credits consistency

支付 webhook 以供应商事件 ID 去重，先保存原始事件摘要，再在事务内更新订单或订阅并产生业务事件。credits 使用追加账本作为事实来源，账户余额通过可重算投影或事务内更新维护。AI 运行先预占 credits，成功后结算实际消耗，失败或取消后释放，退款通过反向账本记录完成。人工调整必须带原因和后台审计事件。

### Payment provider, checkout and reconciliation

订阅模块通过支付 provider port 屏蔽供应商差异。端口覆盖订阅 checkout、一次性 checkout、webhook 验签、订阅状态查询和退款映射，Stripe 作为首个适配器。checkout 请求绑定 workspace、price version、金额、币种和幂等键，重复请求返回同一外部 checkout 结果。支付事件先按 provider 与 event ID 去重，再在事务内更新订单或订阅。订阅状态重新拉取支持后台手动和 River 定时入口，远端状态需要经过本地状态机和时间戳校验，不能覆盖更晚的退款、拒付或人工冻结事实。

### AI catalog and provider adapters

AI 能力目录保存能力、模型、供应商、路由、价格版本、输入约束和输出类型。运行时根据空间配置、能力可用性、价格版本和后台路由选择 ProviderAdapter。OpenRouter 主要承载文本与多模型路由，Replicate 和 fal.ai 承载图像、音频和视频等异步任务。适配器统一返回外部请求 ID、状态、输出引用、成本快照和可分类错误。webhook 与轮询都通过幂等状态机更新 AI 运行。

### Web, i18n and content

Next.js App Router 使用 `/[locale]` 作为公开和用户页面前缀。语言资源按命名空间维护，服务端根据 URL、用户偏好和默认语言解析 locale。产品名称、能力描述、计划名称和 CMS 内容保存本地化字段。页面元数据、canonical、hreflang、JSON-LD、sitemap 和 robots 从发布内容生成。shadcn/ui 作为组件基线，Tailwind CSS 4 负责主题 token、布局和响应式样式。

公开页面对已发布 locale 内容执行 prerender，并在发布、撤下或适用的回滚操作后触发 revalidation。`llms.txt` 汇总已发布的产品、文档和博客链接，排除登录区、后台、草稿、预览和私有文件。博客和产品文档使用独立内容类型、导航和索引规则，公开站仍由 Next.js 统一渲染。

### Blog and documentation editing

扩展 PostgreSQL 的 `content_entries`，显式区分博客、产品文档和既有落地页，用 `(kind, locale, slug)` 替代全局 slug 唯一键。迁移保留已有条目的 ID、正文、状态和公开地址。博客按发布时间排序，文档按运营设置的目录顺序排列。后台共享 Markdown 编辑与预览，正文使用与公开页面相同的安全渲染规则，禁用原始 HTML。

内容模块负责单条记录的状态转换。保存时以读取时的 `updated_at` 为条件原子更新，每次成功写入生成新的并发标记。审核绑定本次内容，编辑已送审或已批准的草稿会清除旧审核结果。Admin API 及既有发布入口共用同一用例，区分条目不存在、冲突和发布成功。内容更新与审计同事务提交，提交成功后更新公开缓存、metadata、sitemap 与 `llms.txt`，下线也要使旧缓存失效。

后台使用独立会话和现有 CSRF、敏感操作重新验证机制。查看使用 `content.read`，创建与编辑使用 `content.configure`，审核使用 `content_review`，发布使用 `content.publish`。博客和产品文档直接发布不要求新鲜会话验证，内容归档和撤回以及站点设计发布、撤销和回滚继续要求新鲜的管理员 MFA 验证。保存并下线同时校验编辑与发布权限；直接修改已发布正文并“审核并发布”还须校验审核权限。分工审核时，编辑先保存草稿，审核者确认内容，发布者发布已审核条目。审计仅保留操作事实与结果摘要。

博客和产品文档各语言分别保存。首发与后续替换按语言独立直接发布，不要求另一语言存在或审核通过。公开语言链接仅指向对应语言的已发布条目。

### Email and asynchronous work

事务邮件先写入 outbox，再由 River Worker 投递。邮件模板按事件和 locale 版本化，欢迎邮件、收据、密码重置、魔法链接、支付失败和 AI 任务通知都使用相同投递模型。任务包含幂等键、租约、有限重试和失败分类。不可重试失败进入可供后台处置的状态，避免无限重试。

### R2 and observability

R2 对象 key 包含空间、用途和版本，私有对象只通过短期签名地址访问。上传先创建绑定 workspace、用途、版本、大小、content type 和摘要的上传意图，再返回短期 presigned URL。完成上传时重新检查会话、空间权限、TTL 和对象元数据，校验成功后进入验证或 ready 状态，过期和未完成对象由清理任务回收。项目资料、尽调文件、AI 输出、数据库备份和 WAL 归档使用独立前缀和权限。API、Admin API 和 Worker 输出结构化日志、request ID、trace ID 和基础指标，并对 Cookie、密码、供应商密钥和完整外部响应脱敏。

### Browser verification and developer onboarding

复用现有 Playwright runner，使用隔离的 PostgreSQL、provider stub、邮件 outbox 和 R2 测试实现。E2E 覆盖 clean checkout 后的启动、邀请注册、登录、checkout、webhook、订阅状态同步、AI 运行、文件上传和公开 SEO 页面。开发者 onboarding 维护依赖安装、环境变量、迁移、服务启动顺序、测试命令、Playwright 报告位置和常见故障排查。

## Risks / Trade-offs

- [Risk] 删除历史模块会使旧路由和旧契约无法继续部署。→ [Mitigation] 在删除前提交可恢复快照，保留文档与证据，并在迁移说明中记录删除范围。
- [Risk] 模块内用例可能出现重复的跨域流程。→ [Mitigation] 以领域不变量确定单一编排主责，跨模块调用只通过显式端口和事件完成。
- [Risk] 多供应商能力、状态和错误语义存在差异。→ [Mitigation] ProviderAdapter 固定生命周期和错误分类，保留供应商原始 ID 与成本快照。
- [Risk] webhook、Worker 重试和外部调用可能产生重复副作用。→ [Mitigation] 使用事件 ID、业务幂等键、状态机和可重试边界，外部调用前后保存 attempt。
- [Risk] 本地化内容和 SEO 页面可能出现缺失翻译。→ [Mitigation] 发布检查要求默认语言完整，缺失 locale 使用稳定回退并在后台显示校验结果。
- [Risk] 删除旧迁移后环境基线不一致。→ [Mitigation] 在临时空库执行全量迁移和回滚检查，生成 schema 摘要并将数据库检查纳入验收任务。
- [Risk] 外部 starter 的开箱即用模式可能把 Wasp、Prisma、PgBoss 或单用户权限假设带入 SaaSForge。→ [Mitigation] 在 design.md 和 traceability.md 固定采用、改写、排除清单，9.4 在最终复核时检查依赖、数据模型和服务边界。
- [Risk] 支付 provider 的状态语义和重拉结果可能覆盖本地更晚事实。→ [Mitigation] 使用 provider event ID、幂等键、状态机、来源时间和人工处置状态，重新拉取只允许经过明确的状态转换。
- [Risk] 预签名上传可能绕过空间权限或留下未完成对象。→ [Mitigation] 上传意图绑定 workspace 和版本，完成时二次授权与元数据校验，并由清理任务回收过期对象。
- [Risk] 公开 prerender 或 `llms.txt` 泄露草稿和私有内容。→ [Mitigation] 只读取已发布版本，生成前执行公开性检查，并为草稿、预览、后台和用户区输出 noindex 或排除结果。
- [Risk] 引入独立 Astro 应用会形成第二套前端运行时。→ [Mitigation] 本变更只固定 Next.js 下的文档与博客内容边界，独立 Astro 应用另行立项。
- [Risk] E2E 依赖外部支付、邮件和对象存储导致结果不稳定。→ [Mitigation] 使用隔离 provider stub、测试 outbox、临时数据库和可重复 seed，保留 Playwright 报告与失败证据。
- [Risk] Open SaaS 曾披露通用用户更新操作允许修改 `isAdmin` 和 `subscriptionPlan` 的安全漏洞。→ [Mitigation] SaaSForge 的身份和后台操作使用字段级输入约束、独立会话受众、step-up 和权限回归测试，不复用通用 User 更新入口。[Security Incident](https://docs.opensaas.sh/blog/authors/martin/)
- [Risk] OAuth 低层状态处理、魔法链接占位入口或生成式认证 UI 可能被误判为完整生产能力。→ [Mitigation] 3.2、3.3 和 3.6 必须完成 HTTP 接线、持久化、outbox、会话建立和契约生成，9.2 通过真实登录流程复核后才能标记完成。

## Migration Plan

1. 对当前工作区完成引用盘点，确认与 SaaSForge 无关的模块、路由、契约、测试夹具和迁移集合。
2. 创建独立 Git 提交保存删除前快照，确保可以恢复历史文件和提交。
3. 删除历史业务实现与旧入口，重建 `apps/web`、User API、Admin API 和 Worker 的最小装配骨架。
4. 建立新的 PostgreSQL migration 基线，按模块创建表、索引、约束和 River 所需结构。
5. 按 tasks.md 的顺序实现支付 provider 与 checkout、身份、R2 上传、公开内容渲染、前端页面和后台页面，每个可交付任务独立提交并运行聚焦验证。
6. 建立 clean-checkout onboarding 和 Playwright 隔离环境，先完成关键业务链路的 E2E，再运行契约生成检查、迁移检查和进程 smoke。
7. 完成所有任务后，在稳定基线上运行一次完整 `pnpm check`，并复核 prerender、`llms.txt`、文档与博客索引边界。
8. 发布前只启用已验证的 OAuth、支付、SMTP、AI 供应商和 R2 配置，并通过后台审计确认路由和价格版本。

