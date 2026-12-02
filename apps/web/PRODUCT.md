# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

SaaS 产品团队使用 SaaSForge 搭建和扩展通用 SaaS 产品。运营人员使用 Admin Console 管理用户、空间、订阅、Credits、AI 供应商、内容和审计记录。

## Product Purpose

SaaSForge 是一个可复用的通用 SaaS 基础，提供认证、空间、订阅与计费、Credits、AI 能力、通知、内容管理、文件和运营后台的共同实现。产品成功标准是团队可以在保留身份、权限、账本、队列和外部供应商边界的前提下，快速构建新的 SaaS 业务。

## Positioning

SaaSForge 将可复用的 SaaS 核心能力与可验证的安全、权限、账本、队列和供应商边界组合在同一模板中，减少每个新产品重复实现这些基础能力的成本。

## Operating Context

- 用户在公开站点、认证页面和 locale 前缀的用户控制台中完成登录、空间工作、订阅、Credits、AI 运行和个人账号管理。
- 运营人员在独立 Admin Host 上通过 Admin Console 处理用户、空间、支付、Credits、AI 供应商、内容和审计操作。
- Web 前端通过 Go User API 和 Admin API 访问业务能力，Go Worker 执行 River 任务并连接 PostgreSQL、对象存储、邮件、支付和 AI 供应商。
- 产品支持 `zh-CN` 和 `en-US`，用户端路径使用 `/{locale}`，后台路径使用 `/admin/{locale}`。

## Capabilities and Constraints

- 前端使用 Next.js、TypeScript、React、shadcn/ui 和 Tailwind CSS。
- 后端使用 Gin 构建独立 User API 和 Admin API，使用 Go Worker 执行异步任务。
- PostgreSQL 是业务事实源，文件和媒体使用对象存储，API 契约由 OpenAPI 与生成的 TypeScript 客户端维护。
- 首版 AI 供应商包括 OpenRouter、Replicate 和 fal.ai，供应商、能力、路由和价格由后台管理。
- 用户端与后台使用独立 Host 和权限边界，Admin session、CSRF、MFA、step-up 和 API audience 需要保持隔离。
- 现有设计强调稳定 locale URL、认证回跳安全、幂等账本、事件或队列驱动的副作用和按业务模块归属的领域边界。
- 视觉工作优先复用现有主题 token、基础 UI 和 shadcn/ui 组件。账户、设置、控制台和后台属于 Operate 场景，任务完成效率和可扫描性优先。

## Brand Commitments

- 产品名称为 SaaSForge。
- 界面使用清晰、直接、可操作的产品语言。
- 双语界面必须保持相同的信息结构、权限语义和交互结果。

## Evidence on Hand

- 当前 Web 应用位于 `apps/web`。
- 项目总体范围和架构基线位于 `docs/superpowers/specs/2026-11-23-saasforge-design.md`。
- 当前 locale 消息和导航实现位于 `apps/web/messages`、`apps/web/i18n`、`apps/web/components/locale-switcher*`。
- 当前产品没有单独确认的品牌图稿、客户案例或外部证明材料，后续界面工作不得虚构这些内容。

## Product Principles

- 复用经过验证的身份、权限、账本、队列和供应商边界。
- 让业务模块主责自己的数据、不变量和用例。
- 用稳定的 API code、locale key 和资源标识连接界面与业务事实。
- 保持用户端、Admin、API 和 Worker 的安全边界清晰可验收。
- 先保证任务流程、可读性和可访问性，再增加视觉表达。

## Accessibility & Inclusion

- 交互控件需要提供可见焦点、键盘操作和明确的可访问名称。
- 语言切换、认证回跳、错误反馈和权限状态需要在 `zh-CN` 与 `en-US` 下保持可理解。
- 用户端与后台页面需要覆盖窄屏和宽屏布局，错误和加载状态必须提供可感知反馈。
