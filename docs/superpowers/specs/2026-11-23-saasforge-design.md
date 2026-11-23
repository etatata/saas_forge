# SaaSForge 通用 SaaS 模板需求与技术设计

## 1. 文档状态

本文档是 SaaSForge 的需求与技术设计基线，记录当前确认的范围、架构边界、模块职责、迁移策略与验收要求。本文档只描述设计和规划，不表示功能已经实现、供应商已经接通或生产环境已经启用。

当前工作目录为 `/Users/ll/work/saas_forge`。仓库正在从原有 `apps/merchant-web` 迁移到 `apps/web`，工作区存在大量删除与新增文件。实施前需要先建立清晰的 SaaSForge 基线提交，避免把这次模板工作和既有业务迁移混在同一快照中。

## 2. 结论

SaaSForge 采用“当前项目技术基础清理 + 通用核心重建”的路线。

当前项目已经具备用户认证、空间成员、RBAC、邮箱 outbox、支付订单、credits、R2 文件、Worker、PostgreSQL 迁移、Gin 双 API、OpenAPI、后台和测试守卫。全新开发会重复实现这些基础能力，并重新承担会话安全、支付幂等、账本一致性、任务租约和文件访问的验证成本。

改造范围聚焦通用 SaaS 核心。店映创作、素材、镜头、媒体、工作流、历史 merchant 兼容逻辑和专属数据迁移从 SaaSForge 基线删除。SaaSForge 的用户接口、订阅模型、AI 目录、CMS 和 SEO 使用通用命名与新表。

## 3. 路线比较

| 方案 | 复用能力 | 主要成本 | 风险 | 结论 |
| --- | --- | --- | --- | --- |
| 当前项目直接重命名 | 高 | 批量改名、路由重构、历史契约迁移 | 破坏历史表、测试和 OpenSpec 边界 | 不采用 |
| 当前项目清理并重建通用核心 | 高 | 清理历史模块、建立新迁移基线、新增订阅和通用 AI | 需要完成一次性基线切换 | 采用 |
| 完全全新开发 | 低 | 重建认证、支付、credits、Worker、后台和部署 | 交付周期更长，基础安全回归成本高 | 不采用 |

当前仓库直接作为 SaaSForge 模板仓库。清理完成后以新的迁移基线、目录结构和命名继续开发，不保留店映业务代码和历史业务迁移。

## 4. 当前项目盘点

### 4.1 已有可复用能力

- Next.js 16、React 19、Tailwind CSS 4、shadcn/ui 配置和主题 token。
- Gin 用户 API、Gin Admin API 和独立 Go Worker 进程入口。
- PostgreSQL 版本化迁移、事务封装、健康检查和领域表归属守卫。
- 用户、邮箱验证、密码找回、会话、管理员 MFA、空间成员和 RBAC。
- SMTP 投递、邮件 outbox、重试和回执。
- Payment Provider 边界、支付订单、支付 attempt、回调幂等和退款。
- credits wallet、ledger、reservation 和运营调整基础。
- River 任务运行、租约、恢复、通知和后台任务查询。
- filevault、R2 或 OSS 适配、签名访问、文件版本和副本。
- OpenAPI 源契约、bundle、TypeScript API Client、审计和 telemetry。

### 4.2 需要新增或重新建模的能力

- Google OAuth、GitHub OAuth、魔法链接和统一账号绑定。
- 通用订阅、周期权益、试用、升级降级、一次性买断和发票摘要。
- 通用 credits 价格规则和 AI 用量结算。
- Provider-neutral AI catalog、capability version、route、price version 和 run。
- OpenRouter、Replicate、fal.ai 三个供应商适配器。
- 中文与英文 `/[locale]` 路由、翻译资源和本地化数据。
- 欢迎邮件、支付收据、订阅通知和 AI 运行通知模板。
- CMS 页面、博客、草稿、发布版本、SEO metadata、sitemap 和 robots。

### 4.3 需要删除的历史业务

- `assets`、`catalog`、`creation`、`media`、`workflow` 和营销视频流程。
- 当前 `billing` 中的店映报价、预占、交付和成本保护规则。
- 当前 `ai` 中绑定百炼、镜头、工作流、证据和媒体生成的实现。
- `merchant` 命名的历史路由、页面、客户端类型和兼容 API。
- 与上述模块绑定的 OpenAPI 路径、生成客户端类型、测试夹具和专属配置。

上述模块、专属 API、专属配置和历史业务迁移从 SaaSForge 基线删除。通用身份、空间、通知、文件、支付端口、credits、队列、审计和 telemetry 重新整理为模板核心。

## 5. 目标部署架构

```mermaid
flowchart LR
  Browser[浏览器] --> Web[Next.js Web]
  Web --> UserAPI[Go User API]
  Web --> AdminAPI[Go Admin API]
  UserAPI --> DB[(PostgreSQL 单主库)]
  AdminAPI --> DB
  Worker[Go Worker] --> DB
  DB --> River[River Jobs]
  Worker --> River
  Worker --> R2[Cloudflare R2]
  Worker --> AI[OpenRouter / Replicate / fal.ai]
  Worker --> Pay[Stripe 等支付渠道]
  Worker --> Mail[SMTP / 邮件供应商]
```

### 5.1 进程职责

- Next.js 负责公开营销页、认证页、用户工作区、订阅页、AI 运行页、博客和后台界面。
- Go User API 使用 Gin，负责用户会话、空间、订阅、支付发起、credits 查询、AI 请求和文件授权。
- Go Admin API 使用 Gin，负责后台会话、供应商、能力、价格、退款、credits 调整、内容发布和审计。
- Go Worker 消费 River 任务，负责 AI 调用、支付对账、订阅周期结算、邮件投递、R2 文件处理和恢复任务。
- PostgreSQL 是业务事实源和 River 任务存储。
- Cloudflare R2 保存用户输入、AI 输出、CMS 媒体、数据库备份和 WAL 归档。

### 5.2 Go 包结构

```text
backend/internal/
  identity/                 用户、会话、OAuth、魔法链接、邮箱
  workspace/                空间、成员、角色、设置
  subscription/             计划、周期、权益、订阅状态
  subscription/usecase/     订阅结账与计划变更编排
  payment/                  订单、回调、退款、支付端口
  payment/usecase/          支付回调、退款与对账编排
  credits/                  账户、账本、预占、结算、释放
  ai/catalog/               能力、模型、供应商、路由、价格版本
  ai/execution/             运行、attempt、输出、成本和状态机
  ai/execution/usecase/     AI 运行与 credits、队列、文件编排
  notification/             邮件模板、outbox、投递回执
  content/                  页面、博客、版本、SEO 字段
  content/usecase/          草稿、审核、发布和下线编排
  filevault/                R2 对象、签名 URL、生命周期
  admin/                    后台查询、运营命令、审计读模型
  admin/usecase/             后台高风险操作编排
  queue/                    River 任务端口和 job 定义
  telemetry/                日志、指标、trace 和脱敏
  httpapi/user/              Gin 用户 API 适配器
  httpapi/admin/             Gin Admin API 适配器
  httpapi/callbacks/         支付和 AI 回调适配器
  httpapi/middleware/         Gin 中间件
  bootstrap/                  依赖装配、事务实现和进程启动
```

领域包不依赖 Gin、SQL 类型或供应商 SDK。HTTP handler 只负责协议解码、身份上下文、调用模块 usecase 和错误映射。持久化适配器负责 SQL 与生成查询代码。`bootstrap` 只负责装配依赖，不承载业务规则。

## 6. 跨领域用例编排

SaaSForge 删除历史 `backend/internal/application` 编排包，不新增全局 application 包作为通用编排入口。

跨领域用例放在产生业务结果的模块的 `usecase` 包中。

- 订阅结账归 `subscription/usecase`，调用 payment、credits 和 notification 的语义端口。
- 支付回调归 `payment/usecase`，调用 subscription、credits 和 invoice 的语义端口。
- AI 运行归 `ai/execution/usecase`，调用 ai catalog、credits、filevault、queue 和 notification 的语义端口。
- CMS 发布归 `content/usecase`，调用 filevault、SEO 和 notification 的语义端口。
- 后台运营命令归 `admin/usecase`，调用各领域公开的受控命令或只读查询端口。

每个用例只能有一个归属模块。模块之间通过接口端口和明确的数据传递对象通信。用例在一个授权事务中完成数据库事实写入，外部 HTTP、R2、邮件和 AI 调用在事务提交之后执行。长时间工作通过 outbox 或 River 入队。

每个命令携带幂等键、调用来源和规则版本。领域模块负责状态机和业务不变量，用例负责事务边界、权限重验、跨域端口调用和副作用入队。

## 7. 用户认证与权限

### 7.1 认证方式

- 邮箱密码注册、登录、邮箱验证和密码重置。
- Google OAuth 和 GitHub OAuth。
- 魔法链接请求与单次消费。
- 会话列表、单个会话撤销和全量会话撤销。
- 管理员 MFA 和高风险操作 step-up。

OAuth 使用 state、PKCE、回调域名白名单和一次性授权码。OAuth 账号以 `provider + subject` 唯一。绑定已有账号需要已认证会话、高风险重验和确认。魔法链接只保存哈希 token，设置短时有效期和单次消费。

### 7.2 角色模型

- 用户角色控制个人账号和个人设置。
- 空间角色至少包含 owner、admin、member 和 viewer。
- 平台角色控制用户、空间、支付、退款、credits、AI、CMS、邮件和审计。

前端权限判断用于体验，Gin middleware 和领域权限端口执行最终授权。用户 API 与 Admin API 使用不同会话受众和 CSRF 配置。

## 8. 订阅、支付和 Credits

### 8.1 订阅

计划拥有不可变价格版本、计费周期、币种、试用规则、credits 发放规则和可用区域。首版支持月付、年付、试用、升级、降级、周期末取消和恢复。订阅周期已经发放的 credits 不因计划变更被重算。

### 8.2 一次性购买

一次性商品拥有独立价格版本和权益类型。支付确认后发放 credits 或一次性权益。订单、退款和对账与订阅共用支付事件边界。

### 8.3 支付适配器

支付端口提供创建结账、验证 webhook、同步订阅、获取发票、退款和主动对账能力。Stripe 作为首个适配器候选，其他渠道沿用同一端口。业务层只使用内部订单、订阅、发票和退款事实。

### 8.4 Credits 账本

```text
credit_accounts
credit_ledger_entries
credit_reservations
credit_grants
credit_adjustments
```

账本只追加写入。账本类型包含 subscription_grant、one_time_purchase、manual_adjustment、reservation、settlement、release 和 refund_reversal。AI 任务先预占，成功后结算实际用量，失败后释放。供应商结果未知时保留预占并进入核对状态，禁止重复扣费。

客户 credits 价格和供应商成本分别快照。金额使用最小货币单位整数，币种在订单生效后不可修改。

## 9. AI 能力和供应商

### 9.1 能力目录

```text
ai_providers
ai_provider_endpoints
ai_capabilities
ai_capability_versions
ai_models
ai_routes
ai_price_versions
ai_runs
ai_run_attempts
ai_outputs
```

能力版本描述输入输出 schema、同步或异步模式、文件类型、尺寸、时长、语言、区域、限额和可见状态。价格版本保存客户 credits 价格、供应商成本估算、币种、生效时间和毛利规则。

### 9.2 三家供应商

- OpenRouter 负责统一文本模型入口，目录控制模型 ID、参数白名单和路由策略。
- Replicate 通过 prediction 执行模型，短任务可以同步返回，长任务使用异步 prediction、webhook 或轮询。
- fal.ai 通过 queue request 执行异步模型，保存 request ID、status URL、result URL 和 cancel URL。

供应商密钥只通过服务端凭据引用获取。后台显示脱敏状态和最后验证时间。普通日志不保存原始请求、原始响应和密钥。

### 9.3 统一执行接口

```go
type ProviderAdapter interface {
    Start(ctx context.Context, input ProviderInput) (ProviderStart, error)
    Poll(ctx context.Context, attempt ProviderAttempt) (ProviderPoll, error)
    Cancel(ctx context.Context, attempt ProviderAttempt) error
    ParseWebhook(ctx context.Context, headers http.Header, body []byte) (ProviderEvent, error)
    EstimateCost(ctx context.Context, input ProviderInput) (ProviderCost, error)
}
```

业务层只接触 capability、run、attempt、output 和 cost。供应商状态统一映射到 queued、running、succeeded、failed、canceled 和 reconciliation_required。

### 9.4 AI 运行流程

1. 用户提交能力键、能力版本、结构化输入、语言、区域和幂等键。
2. User API 验证空间权限、文件引用、能力状态、区域和语言限制。
3. `ai/catalog` 解析有效价格版本和供应商路由。
4. `ai/execution/usecase` 创建 credits 预占，写入 run、审计、outbox 和 River job。
5. Worker 获取租约并调用 ProviderAdapter。
6. 文本保存结构化响应，图片、音频和视频输出先写入 R2，再写入输出记录。
7. 成功时结算实际 credits 和供应商成本。失败时释放预占。结果未知时进入核对状态。

## 10. 数据库与类型安全

- PostgreSQL 使用单主库。用户 API、Admin API 和 Worker 共享数据库事务边界。
- 版本化 SQL migration 是 schema 主入口，表按领域维护主责。
- sqlc 根据 schema 和显式查询生成 pgx v5 查询代码。
- 生成代码放在 store 或 persistence 适配器，领域包使用语义端口。
- CI 检查空库迁移、重复迁移、schema 漂移、sqlc 文件新鲜度和 OpenAPI 类型新鲜度。
- 所有租户级表带 `workspace_id`，跨租户查询经过授权查询端口。
- 数据库备份和 WAL 归档写入 Cloudflare R2 独立前缀。

选择 sqlc 作为类型安全查询生成工具。它保留 PostgreSQL 约束、查询透明度和领域表主责，也避免在每个领域中复制一套 Active Record 规则。

核心表包括以下集合。

```text
users, user_sessions, oauth_accounts, magic_link_tokens
workspaces, workspace_members, workspace_roles
subscription_plans, subscription_prices, subscriptions, subscription_events
one_time_products, payment_orders, payment_events, refunds, invoices
credit_accounts, credit_ledger_entries, credit_reservations
ai_providers, ai_capabilities, ai_capability_versions, ai_models
ai_routes, ai_price_versions, ai_runs, ai_run_attempts, ai_outputs
notification_templates, notification_outbox, notification_deliveries
content_pages, blog_posts, content_revisions, seo_metadata
files, audit_logs
```

## 11. 国际化、邮件和 CMS

### 11.1 国际化

- 首版支持 `zh-CN` 和 `en-US`。
- Next.js 使用 `/[locale]` 路由。
- 用户或空间语言偏好优先于请求头，未设置时使用站点默认语言。
- UI、后台、邮件、能力描述、计划名称、价格说明、错误码和 SEO 元数据使用语言资源。
- CMS 页面、博客和目录名称支持本地化字段。
- prompt、文件名和 AI 输出保留原文，并保存内容语言标识。

### 11.2 事务邮件

邮件模板按 `template_key + locale + version` 唯一。业务事务写入 outbox，Worker 负责投递、重试、失效校验和回执。首版模板包含欢迎、邮箱验证、魔法链接、密码重置、订阅确认、支付收据、退款、credits 发放、AI 完成和 AI 失败。

### 11.3 SEO 和 CMS

公开路由包含以下集合。

```text
/[locale]
/[locale]/pricing
/[locale]/blog
/[locale]/blog/[slug]
/[locale]/pages/[slug]
/[locale]/sitemap.xml
/[locale]/robots.txt
```

CMS 支持页面、博客文章、分类、草稿、预览、审核、发布、下线、作者、封面资源、摘要、canonical、Open Graph、JSON-LD 和索引开关。已发布版本不可被直接覆盖，修改生成新草稿和新版本。登录区、后台、草稿预览和私有文件统一 noindex。

## 12. 前端基线

- 使用 Next.js App Router、TypeScript strict、Tailwind CSS 4 和 shadcn/ui。
- `components/ui` 维护 shadcn/ui 基础组件源码。
- `components/marketing` 维护落地页、定价页和博客区块。
- `components/admin` 维护后台组合组件。
- 样式优先使用 Tailwind CSS 4 utility 和语义 CSS token。
- 主题颜色、圆角、字体、暗色模式和空间品牌通过 CSS 变量管理。
- 用户路由使用 `user` 语义，历史 `merchant` 页面逐步迁移或保留兼容入口。

## 13. API 分组

### 13.1 用户 API

```text
POST /v1/auth/register
POST /v1/auth/login
POST /v1/auth/logout
POST /v1/auth/magic-link/request
POST /v1/auth/magic-link/consume
GET  /v1/auth/oauth/{provider}/start
GET  /v1/auth/oauth/{provider}/callback
POST /v1/auth/oauth/{provider}/link
DELETE /v1/auth/oauth/{provider}/link
GET  /v1/auth/me
GET  /v1/plans
POST /v1/checkout/subscription
POST /v1/checkout/one-time
GET  /v1/subscription
POST /v1/subscription/change
POST /v1/subscription/cancel
GET  /v1/credits/balance
GET  /v1/credits/ledger
GET  /v1/ai/capabilities
POST /v1/ai/runs
GET  /v1/ai/runs/{id}
POST /v1/ai/runs/{id}/cancel
```

### 13.2 回调 API

```text
POST /v1/payments/webhooks/{provider}
POST /v1/ai/webhooks/{provider}
```

回调先验签并保存事件摘要，再调用归属模块的 usecase。回调 handler 不直接修改多个领域表，也不执行长时间外部调用。

### 13.3 Admin API

```text
/admin/users
/admin/workspaces
/admin/roles
/admin/plans
/admin/subscription-prices
/admin/payment-orders
/admin/refunds
/admin/credit-adjustments
/admin/ai/providers
/admin/ai/capabilities
/admin/ai/routes
/admin/ai/prices
/admin/ai/runs
/admin/email-templates
/admin/content/pages
/admin/content/blog
/admin/content/revisions
/admin/audit
```

## 14. 错误、重试与一致性

- 参数错误、权限错误、能力未启用和额度不足属于确定失败，数据库事务回滚。
- 供应商限流、网络异常和临时 R2 故障进入有限重试。
- 供应商已接受请求但结果未知时进入 `reconciliation_required`，由 Worker 查询或后台核对。
- 重试复用同一 `run_id` 和 `attempt_key`，禁止重复预占 credits。
- 支付事件按供应商事件 ID 去重。乱序事件依据本地状态机和版本检查处理。
- 邮件投递失败保留 outbox 状态和重试次数，不影响已经提交的核心事务。
- 内容发布失败保留草稿和审核状态，不产生半发布页面。
- API 返回稳定错误码、可本地化参数和 trace ID，不返回密钥、原始供应商响应或跨空间信息。

## 15. 改造实施顺序

### 阶段一，固定基线

建立 SaaSForge 专用分支或 worktree，记录当前 `apps/web` 迁移状态。确认 `apps/merchant-web` 删除与新目录迁移属于同一批次，再进入模板改造。

### 阶段二，抽取核心

稳定 identity、workspace、notification、filevault、queue、telemetry、Gin middleware、OpenAPI 和 Admin 会话。新代码使用 `user` 语义，同时删除旧 merchant 路由和兼容入口。

### 阶段三，商业基础

新增 subscription、一次性商品、通用 payment usecase、credits 价格规则、订阅周期结算、退款和对账。现有店映 billing 继续维护原领域规则。

### 阶段四，AI 基础

新增 ai catalog、capability version、route、price version、run 和 attempt。复用现有 AI 执行内核中的幂等、租约、成本记录和结果未知恢复机制。业务流程归 `ai/execution/usecase`。

### 阶段五，供应商适配

按 OpenRouter、Replicate、fal.ai 的顺序接入适配器，分别验证同步结果、队列状态、webhook、轮询、取消、输出归档和成本快照。

### 阶段六，内容与前端

完成 `/[locale]` 路由、认证页、订阅页、AI 运行页、CMS、博客、落地页和 SaaSForge Admin 壳层。组件优先使用 shadcn/ui，样式优先使用 Tailwind CSS 4。

### 阶段七，模板化导出

通用核心稳定后，仓库本身即作为 starter 模板。完成迁移基线、部署说明、环境变量说明和完整门禁。

## 16. 验收基线

### 16.1 认证与权限

- 邮箱、Google、GitHub 和魔法链接都能完成登录流程。
- OAuth state、PKCE、回调白名单、账号绑定和重复消费可验证。
- 用户、空间成员和后台角色无法跨边界访问资源。
- 高风险后台操作要求 step-up、幂等键和审计记录。

### 16.2 支付与 Credits

- 订阅、一次性购买、计划变更、取消、恢复和退款可验证。
- 重复、乱序、晚到 webhook 和对账异常不会重复发放或扣除 credits。
- credits 预占、结算、释放和退款回收保持一致。
- 客户价格、供应商成本、币种和价格版本可追溯。

### 16.3 AI 执行

- OpenRouter、Replicate 和 fal.ai 能按能力键执行。
- 文本、图片、音频和视频覆盖同步或异步运行状态。
- Worker 重启、供应商限流、重复回调、回调丢失、结果未知和 R2 写入失败都有恢复路径。
- AI 输出只对当前空间可见，运行可追溯到能力版本、模型、供应商、价格、credits、attempt 和输出。

### 16.4 数据与部署

- PostgreSQL 从空库可完成迁移，重复执行迁移不会产生差异。
- sqlc 查询、OpenAPI 类型和迁移 schema 通过新鲜度检查。
- Docker 可启动 Next.js、User API、Admin API、Worker、PostgreSQL 和本地测试依赖。
- River 任务租约、重试、失败恢复和死信行为可验证。

### 16.5 国际化、邮件、CMS 与 SEO

- 中文与英文路由、界面、后台、邮件、目录、价格和 CMS 内容可独立发布。
- 欢迎、验证、魔法链接、密码重置、支付收据、订阅和 AI 通知按 locale 投递。
- 博客和落地页支持草稿、预览、审核、发布、下线和版本回滚。
- 公开页面生成 canonical、hreflang、Open Graph、JSON-LD、sitemap 和 robots。
- 登录区、后台、草稿、私有文件和未发布内容不会进入 sitemap 或索引。

## 17. 已确认决策

- 项目名称为 SaaSForge。
- 目标是通用 SaaS 开发模板。
- 基于当前项目抽取改造，后续可导出独立 starter 仓库。
- 采用 Next.js、Gin User API、Gin Admin API、Go Worker、PostgreSQL、River、Cloudflare R2 和 Docker。
- 前端优先使用 shadcn/ui，样式优先使用 Tailwind CSS 4。
- 首版支持邮箱、Google OAuth、GitHub OAuth、魔法链接和角色权限。
- 首版支持订阅、一次性购买、Stripe 候选适配器和 webhook。
- 首版支持 OpenRouter、Replicate 和 fal.ai，后台可以切换供应商路由。
- 首版支持中文 `zh-CN` 和英文 `en-US`，使用 `/[locale]` 路由。
- 跨领域用例归属各业务模块的 `usecase` 包，不新增全局 SaaSForge `backend/internal/application`。
- 与通用 SaaS 无关的店映业务模块、历史 merchant 入口、专属契约、测试夹具和旧迁移全部从 SaaSForge 基线删除。
