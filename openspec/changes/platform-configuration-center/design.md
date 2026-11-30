# Design

> 后续决策：项目业务文件的供应商和切换方式以[整体切换技术方案](../switch-project-file-storage/design.md)为准。下文保留本变更当时的设计及验收背景。

## Context

本变更的动机见 `proposal.md`，行为边界见四个 capability spec。

当前配置来源分散在 `platformruntime.Config`、`identity.ConfigFromEnv`、`bootstrap.Build` 和后台内存配置服务。邮件只支持由环境变量构造 Resend 或 SMTP sender，OAuth 通过配置的 exchange endpoint 交换身份，R2 remote 已通过 AWS SDK v2 的 S3 client 实现，但存储配置仍是 JSON 文件与环境变量引用。Admin repository 目前负责审计和操作记录，没有配置版本和 secret 存储。

当前工作区处于后端架构收敛阶段。filevault 已有 provider-neutral 的 Location、Receipt、WriteGuard 和物理副本概念，但 migration、bootstrap 和运行时装配仍需补齐。现有 SaaSForge 设计把 R2 作为首版对象存储，并排除了 AWS S3，因此本变更单独引入 R2/S3 配置能力。

## Goals / Non-Goals

**Goals:**

- 建立按 namespace 管理、强类型校验、版本发布、回退、审计和运行时刷新的一致配置生命周期。
- 让 User API、Admin API 和 Worker 使用数据库中的已发布配置快照。
- 支持 R2、AWS S3、Resend、STARTTLS SMTP、Google OAuth/OIDC 以及三家 AI 供应商的后台配置与探测。
- 保护凭据，支持 secret reference 和加密密文两种存储方式。
- 保留现有启动引导配置的环境或 Secret Manager 来源。
- 让对象存储切换只影响后续新写入，历史对象继续按物理副本位置访问。

**Non-Goals:**

- 不把 DATABASE_URL、根加密密钥、会话签名密钥、服务地址或 Origin 放入后台配置中心。
- 不把所有领域的业务配置迁移到一个无 schema 的通用 key/value 表。
- 不在本变更中提供全量历史对象搬迁、跨云双写或跨租户独立存储凭据。
- 不替换现有 AI 目录、支付、CMS 和运营参数的领域主责，只为后台提供统一入口和状态聚合。
- 不引入新的云厂商 SDK，复用已有 AWS SDK v2，并保留现有 OSS 兼容读取的迁移空间。

## Decisions

### Namespace registry with strict schemas

配置中心提供 namespace registry。每个 namespace 注册输入类型、已发布快照类型、schema 版本、默认值、脱敏逻辑、探测器和适配器构造器。数据库可以使用带 namespace、schema version 和 payload 的版本记录，但所有读写必须经过 namespace 类型校验。这样可以复用版本发布机制，又能阻止任意 JSON 直接进入运行时。

候选方案包括为每个配置组建一张宽表，以及使用无约束 key/value 表。宽表会让新增 provider 频繁修改 schema，无约束表会把规则泄漏到 HTTP handler，选择 namespace registry 能保持扩展和边界清晰。

### Independent namespace publishing

存储、邮件、OAuth 和平台参数分别发布版本。发布流程先在事务外执行外部探测，再在事务内使用 expected revision 锁定当前版本，写入新版本、当前指针、操作者、原因和审计事实。重复幂等键返回原结果。

全局配置集原子发布能够让多个 provider 同步变化，但会让邮件和存储的失败互相阻塞。namespace 独立发布降低故障影响，并仍由一个后台入口统一管理。

### Secret reference with encrypted fallback

配置版本只保存 secret reference 和脱敏元数据。secret provider 通过端口读取真实值，部署没有外部 secret manager 时使用由启动引导密钥保护的独立加密密文。后台请求的 secret 字段只写入，不在 GET、历史版本、审计、日志和错误中回显。

启动引导密钥继续由环境或 Secret Manager 提供，禁止使用数据库中的运行时配置解密自身所需的根密钥。

### Runtime snapshot and notification

每个进程持有按 namespace 分组的 immutable snapshot。启动时从数据库读取当前版本并构造适配器。发布事务成功后发送 PostgreSQL NOTIFY，并由进程监听或短周期版本检查触发刷新。新适配器构造和探测完成后使用原子替换。刷新失败保留上一快照，并在 readiness、日志和指标中记录当前版本与目标版本差异。

这种方式适配 User API、Admin API 和 Worker 的多进程部署，也避免把数据库事务和外部连接建立绑定在同一事务内。

### AI provider configuration and runtime consumers

首版每家一个账号，使用固定映射 `ai-openrouter`、`ai-replicate`、`ai-falai` 对应运行时标识 `openrouter`、`replicate`、`fal.ai`。配置中心负责连接、凭据和配置版本，AI 目录负责模型、业务启用状态、路由优先级和 Credits 定价。平台配置的 namespace 数据库约束、schema registry、OpenAPI 和客户端同步扩展。复用当前版本表、发布事务和通知。各家独立加锁、比较版本并记录审计。

首次发布使用 expected revision 0。已有环境凭据按供应商逐家迁移，后台只显示来源和是否已设置。首次发布后，重启或刷新失败均以该供应商的数据库版本为准。沿用密钥由服务端解析现有凭据引用，显式替换时分配新引用并独立加密。根密钥由部署注入。API 响应、普通版本 JSON、探测记录和日志均排除原始密钥。地址默认使用官方服务，生产请求仅向该供应商受信的目标传送凭据。

探测在发布事务外运行，结果关联供应商、草稿版本和凭据引用。OpenRouter 使用当前 Key 查询，Replicate 使用当前账号查询。fal.ai 推理鉴权使用 Key 前缀，实施时须核实普通推理 Key 可调用的只读鉴权接口。无法取得有效证明时展示“未验证”并阻止发布。探测不提交推理任务。回退前重新验证历史配置，成功后创建新的发布版本。参考 [OpenRouter Key 查询](https://openrouter.ai/docs/api/api-reference/api-keys/get-current-key)、[Replicate 账号查询](https://replicate.com/docs/reference/http/#account.get) 和 [fal.ai 推理鉴权](https://fal.ai/docs/api-reference/inference-api/queue/submit-path)。

当前 bootstrap 的环境变量适配器用于回调，Worker 通过另一组默认适配器提交任务。实施时让两个入口从同一已发布版本构造各自进程的真实适配器，通过版本通知和轮询补偿刷新。按供应商和进程报告目标版本、已加载版本及脱敏错误，刷新失败沿用该进程上一有效版本，无有效版本时报告不可用。新提交时持久化供应商、配置版本和上游请求标识，使任务在轮换和进程重启后仍可定位原账号，查询结果并按供应商协议处理回调。历史凭据已撤销时记录明确的失败原因，禁止以新账号重新提交同一任务。

### Storage adapter and physical placement

将当前 R2 S3 client 抽为通用 S3-compatible adapter。R2 使用 auto region 和 R2 endpoint，AWS S3 使用标准 region 和 AWS endpoint。两者共用条件写入、读取、删除、摘要校验和 SigV4 presign。私有对象的上传和下载通过独立 signer port 生成短期地址。

存储后端配置、当前路由版本和物理副本属于 filevault 主责。每个物理副本保存 backend ID、provider、bucket、region、object key、SHA-256、字节数和写入路由版本。新路由只决定新写入，历史副本按保存的 Location 读取。旧后端可以停止新写入，但有引用时仍保留读取凭据和适配器。

现有 `storage_objects` 和 filevault replica 的迁移需要先完成 canonical placement 归属核对。未知物理位置的历史对象不得在没有补齐事实的情况下被标记为可迁移或删除。

### Mail sender registry

邮件 namespace 生成 Resend 或 STARTTLS SMTP sender snapshot。identity 的邮件请求继续只写入 outbox，Worker 在发送时从 sender registry 取得当前快照。sender 更换不修改既有 outbox 消息和幂等键。后台测试发送使用显式收件地址，并把结果保存为脱敏探测摘要。

### OAuth provider registry

Google OAuth namespace 生成 provider registry snapshot，支持标准 OIDC discovery 和 token exchange，同时保留现有 exchange endpoint 作为迁移兼容字段。identity 的 state 记录绑定 provider、redirect、PKCE verifier 和配置版本。配置轮换后新流程使用新 snapshot，旧 state 按绑定版本完成或安全失效，已有 session 不受影响。

### Admin API and page

Admin API 以 `/api/v1/admin/platform-config/:namespace` 为统一入口，提供读取、草稿、测试、发布、历史和回退操作。读取使用 platform-config.read，修改使用 platform-config.configure，并要求真实 CSRF、step-up、expected revision 和幂等键。平台配置页面放在 `/admin/platform-config`，按 namespace 分组展示状态、草稿、脱敏凭据、探测结果和版本历史。

OpenAPI 源契约先于生成的 bundle 和 TypeScript client 更新。权限目录、后台导航和页面映射同步更新，配置页面使用独立后台入口，不接入用户端导航。

### Startup compatibility and migration

新增配置表和当前指针后，启动流程按以下顺序解析配置。

1. 读取并验证启动引导环境配置。
2. 连接 PostgreSQL，加载已发布 namespace 版本。
3. 对数据库没有版本的 namespace 读取现有环境变量并生成一次性初始版本，记录来源为 environment-import。
4. 数据库版本存在时以数据库版本为准，环境变量不覆盖已发布配置。
5. 构造适配器并执行 readiness 所需检查。

回滚通过发布上一份内容的新版本完成，保留完整版本历史。发布失败只保留草稿和探测记录，不改变当前指针。

## Risks / Trade-offs

- [Risk] 外部 provider 探测可能延迟后台发布。→ [Mitigation] 探测设置超时和有限重试，探测在数据库事务外执行，并保存可查询的失败分类。
- [Risk] 多进程刷新延迟会造成短时间配置不一致。→ [Mitigation] 发布后发送 NOTIFY，进程保留版本号并周期性检查，状态页显示各进程最后生效版本。
- [Risk] 加密密文依赖启动根密钥，密钥轮换会影响历史配置读取。→ [Mitigation] 保存 key version，支持按版本解密并提供受控重加密任务。
- [Risk] 任意 endpoint 配置可能形成 SSRF 或错误的云请求。→ [Mitigation] AWS S3 和 R2 使用严格 endpoint 校验，自定义 endpoint 只允许部署 allowlist，并禁止非 HTTPS、查询参数和内部地址。
- [Risk] 旧 filevault 数据缺少物理 backend 事实。→ [Mitigation] 先完成快照、迁移和未知状态盘点，未补齐位置的对象保持只读并阻止危险删除。
- [Risk] Google client secret 轮换期间存在未完成授权流程。→ [Mitigation] state 绑定配置版本，旧版本只在其有效期内完成，跨版本 redirect、provider 和 verifier 一律拒绝。

## Migration Plan

1. 增加配置版本、当前指针、secret reference、探测记录和存储物理位置 migration，并通过空库和已有快照验证。
2. 实现 namespace schema、secret provider、repository、审计和运行时 registry，但保留旧环境变量读取作为兼容导入。
3. 装配 S3/R2、邮件和 OAuth registry，先在只读或测试环境完成 provider probe。
4. 接入 Admin API、OpenAPI、权限、页面和审计，验证草稿、发布、并发冲突和回退。
5. 逐组启用数据库配置。没有已发布版本的环境继续使用一次性导入，已有版本以后由数据库控制。
6. 完成 R2、AWS S3、Resend、SMTP 和 Google OAuth 的集成与浏览器验收后，移除生产路径中对运行时配置环境变量的依赖。
7. 回滚时发布上一版本的新版本并保留当前数据和审计记录。启动引导配置仍按部署回滚流程处理。
