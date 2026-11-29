# Design

## Context

当前生产入口已经有 canonical `users`、`sessions`、`auth_tokens` 和 `workspace_members`，同时 legacy identity service、旧 SQL store、前端 surface、OpenAPI 和配置仍使用 merchant 语义。历史转换已把 merchant_users 和 workspace_memberships 映射到 canonical 表，但用户资料和头像字段还没有完整的 canonical 存储。

locale 注册页面仍然固定使用邀请注册组件，User API 已经存在无 token 注册分支，客户端仍只暴露邀请注册方法。管理端和 OpenAPI 还保留视频营销、分镜、镜头、作品和媒体资产能力，现有 active source 清零检查没有覆盖这些词。

## Goals / Non-Goals

**Goals:**

- 统一 user 身份域、locale 用户入口、Admin 用户管理和主契约。
- 让通用模板默认支持非邀请注册，并完整定义邮箱验证、幂等、安全校验和 workspace 初始化。
- 让 active SaaS baseline 只包含通用身份、workspace、订阅支付、credits、通用 AI、通知、内容和平台运营能力。
- 清理视频营销垂直页面、逻辑、契约、类型、默认 provider 和重复 Admin 入口。
- 保留历史转换事实、失败记录和明确标记为 historical-only 的材料。

**Non-Goals:**

- 本变更不实现任何新的行业产品能力。
- 本变更不删除历史迁移 SQL、历史审计记录或失败证据。
- 本变更不把视频、营销或其他行业能力重新实现为 SaaSForge 核心能力。

## Decisions

### Canonical user runtime

普通用户统一使用 `user` domain。生产认证使用 canonical users、sessions 和 auth_tokens。Admin 继续使用独立的 admin_users、admin_sessions 和 admin API audience。user Cookie 继续使用现有 `saasforge_session` 与 `saasforge_csrf`，Admin Cookie 继续使用 `saasforge_admin_session`。

### One-time cutover

发布时不读取旧 merchant Cookie、旧 API 或旧 URL。旧 merchant session 和 challenge 在迁移中失效，账户、workspace、成员、资料、头像和审计事实写入 canonical 表。

### Profile and avatar schema

在 canonical users 上补充 status、security_version、profile revision、locale 和 avatar version 所需字段，并创建 user avatar versions 表。profile store、avatar store 和安全校验全部使用 canonical 表。

### Registration policy and onboarding

注册策略使用显式的 `open` 与 `invite` 模式。通用模板默认使用 `open`，部署方可以通过配置启用 invitation 约束。公开注册创建待验证用户，发送本地化邮箱验证 outbox，验证完成后创建个人 workspace 和 owner member。未验证账号不能创建用户会话。

注册写请求统一执行来源与 CSRF 校验，并使用幂等键处理重试。邀请注册沿用一次性 token、邮箱绑定、过期校验和 workspace member 建立流程。前端注册页面、api-client、OpenAPI 和错误码由同一注册策略驱动。

选择显式模式是为了让模板部署方能够在开放注册和受控邀请之间切换。仅保留邀请页面会继续造成当前页面与 API 的语义分裂，完全删除邀请流程又会丢失 workspace onboarding 场景。

### Admin rename and route consolidation

保留用户查询、用户停用恢复、workspace 查询和 workspace 限制能力。权限改为 user.read/user.manage，路径改为 /admin/users，返回类型和审计 action 使用 User* 语义。`/admin` 只保留一棵后台路由树，旧首页和重复兼容入口必须在引用确认后删除。

### Generic SaaS active boundary

active baseline 只维护 identity、workspace、subscription/payment、credits、通用 AI catalog/execution、notification、content/SEO 和平台运营配置。视频任务、营销计划、分镜、镜头、作品复核、生产 profile、媒体系统资产和垂直重生成参数从 active 页面、Admin 导航、HTTP 路径、OpenAPI schema、生成类型、默认配置和测试中移除。

历史数据和验证材料可以保留原始业务词，并通过 historical-only 路径或证据目录排除在 active source 检查之外。后续行业能力必须通过独立扩展边界接入，不能依赖核心模板中的垂直默认值。

### Provider-neutral catalog and template configuration

AI catalog 使用 provider-neutral 的能力、模型、路由和价格版本。能力编辑器不得预填 `video.image_to_video`、`bailian`、`cn-beijing` 或营销视频阶段。核心默认 provider 只保留设计基线中的通用 provider 注册方式。

站点品牌、公开定价、支持 locale、SEO 文案和 provider registry 从站点或平台配置读取。SaaSForge、`zh-CN`、`en-US` 和当前示例价格可以作为默认配置，但不能写死在业务页面和客户端类型中。

### Contract source and active scan

`contracts/openapi/root.yaml` 是唯一完整契约入口。生成 bundle 和 TypeScript client 只从主契约产生，删除重复入口和垂直产品 schema。active source 清零检查覆盖 merchant、店映、video、marketing、storyboard、product-still、bailian 等专属词，并维护历史证据排除清单。

### Historical evidence

历史转换 migration、失败记录、旧 merchant 盘点和验证证据继续保留。active source、runtime、配置、当前契约和当前文案执行 user 与通用 SaaS 清零检查，历史路径列入明确排除清单。

## Risks / Trade-offs

- [Risk] 公开注册的默认 workspace 初始化与邀请注册可能产生不同的 onboarding 状态 → Mitigation 在 user-identity 规范中固定两种模式的结果和幂等行为，并用隔离数据库覆盖重复提交、验证失败和 workspace 建立失败。
- [Risk] 垂直能力可能仍被生成类型或未发现的 Admin 入口引用 → Mitigation 先完成契约引用盘点，再运行生成新鲜度、路由检查和 active source 清零检查。
- [Risk] 配置化品牌和定价可能影响当前默认页面 → Mitigation 保留 SaaSForge 默认配置，并在页面、SEO、sitemap 和 api-client 测试中验证默认配置。
- [Risk] 当前工作区存在其他未提交改动 → Mitigation 每个迁移任务只提交本任务文件，并用路径范围核对提交内容。

## Migration Plan

1. 创建或补充适用的页面映射，记录注册页、用户控制台、Admin 入口和垂直页面退役状态。
2. 补充 user identity 注册策略、邮箱验证、workspace 初始化和 User API 契约失败测试。
3. 迁移前端 locale surface、api-client、配置和文案，按注册策略渲染注册页。
4. 删除或隔离视频、营销、分镜、镜头、作品、系统媒体资产和视频任务的 active 页面、路由、契约、生成类型和默认配置。
5. 合并唯一 OpenAPI 源，重新生成 bundle 和 TypeScript client，清理重复 Admin 路由。
6. 删除 legacy identity store/runtime merchant 查询，清理生成文件和 active imports。
7. 扩展 active source 清零检查，运行注册、身份、HTTP、Admin、前端和契约聚焦测试。
8. 在稳定最终基线运行完整工程门禁，记录失败复验和历史证据引用。

回滚时先撤回 locale 页面入口、注册策略配置和重定向配置，恢复兼容入口。历史转换记录和审计数据保留，代码删除通过迁移前提交恢复。
