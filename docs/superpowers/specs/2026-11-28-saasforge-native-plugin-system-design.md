# SaaSForge 原生插件系统技术方案

## 1. 文档状态

本文档描述 SaaSForge 吸收 Toonflow 插件能力模型后的原生插件系统设计。方案采用 SaaSForge 自有契约，不执行 Toonflow 的 `.tool.js`、`.umd.js`、`.ts` 或其他任意远程 JavaScript。

本文档与 [统一工作台平台与领域工作台技术方案](./2026-11-28-unified-workbench-platform-design.md) 保持增量关系。Agent、Canvas、Skill、AI catalog、ProviderAdapter、credits、filevault 和审批继续使用统一工作台已有边界。

本文档只描述目标设计，不表示插件系统已经实现、市场已经启用或 Provider 已经接通。

## 2. 设计结论

SaaSForge 采用原生声明式插件系统。

- `plugin` 模块维护清单、版本、artifact、审核、workspace 安装、能力授权、调用记录和审计。
- `ai/catalog` 继续维护 Skill、模型、Provider、能力和价格版本。插件模块不创建第二套 Skill Registry 或 Provider Registry。
- Agent Tool 使用 JSON Schema 和服务端已登记的 handler key。插件不能上传并执行服务端代码。
- Canvas Node 首期使用声明式节点 schema 和宿主渲染器。节点不能直接写 Canvas JSON、领域表、credits 账本或 Provider SDK。
- Provider 只允许部署内已编译并登记的 Go `ProviderAdapter`，插件清单保存适配器声明和审核状态。
- Skill 包使用 Markdown 和受限附属资料，版本由 Agent Session 和 Task 冻结。
- Document Extension 后续使用宿主登记的 renderer key 或隔离的 iframe 能力。
- Agent Team、A2A、任意 UMD 和任意服务端 JavaScript 不属于首期范围。

## 3. 目标与范围

### 3.1 目标

- 把 Toonflow 的 Node、Tool、Skill、Provider 和 Ext 能力模型映射到 SaaSForge 的多租户架构。
- 为插件提供不可变版本、来源、digest、兼容矩阵和审核状态。
- 支持平台目录、workspace 安装、启用、停用、撤销和配置保存。
- 让每次插件调用经过 actor、workspace、domain、resource、capability 和 approval 校验。
- 将插件产生的 AI 运行、文件输出、异步任务、credits 和事件接入现有平台事实源。
- 保留完整的安装、调用、策略决策和撤销审计记录。

### 3.2 非目标

- 不兼容 Toonflow 的可执行 `.tool.js`、`.umd.js`、Provider `.ts` 或动态 import 机制。
- 不在 User API、Admin API 或 Worker 进程中运行用户上传的 JavaScript、TypeScript、Bun 或 Node 代码。
- 不允许插件直接访问 PostgreSQL、R2 SDK、支付、身份、credits 账本或进程 shell。
- 不在首期引入第二套 Agent Runtime、Canvas 存储、Skill 版本库或 Provider 执行器。
- 不把插件市场的描述、评分或作者文案当作权限声明。

## 4. 与现有平台的关系

```mermaid
flowchart TB
  Market[插件目录与审核] --> Plugin[Plugin Registry]
  Plugin --> Artifact[Filevault / R2 Artifact]
  Plugin --> Binding[Workspace Plugin Binding]
  Binding --> Policy[Capability Policy]

  Agent[Agent Runtime] --> Tool[Tool Registry]
  Tool --> Policy
  Canvas[Canvas Gateway] --> Node[Declarative Node Registry]
  Node --> Policy
  Skill[Skill Runtime] --> Catalog[AI Catalog Skill Version]
  Catalog --> Policy
  Provider[ProviderAdapter] --> AICatalog[AI Catalog / Price]
  AICatalog --> Execution[AI Execution]

  Policy --> Task[Task / River]
  Execution --> Credits[Credits]
  Tool --> Invocation[Plugin Invocation]
  Node --> Invocation
  Skill --> Invocation
  Provider --> Invocation
  Invocation --> Audit[Audit / Telemetry]
```

`plugin` 负责插件生命周期和治理。实际运行能力归属于现有 Agent、Canvas、AI catalog、AI execution、workspace、filevault、queue、credits 和 telemetry 模块。

目标目录边界如下。

```text
backend/internal/
  plugin/
    domain/
    usecase/
    manifest/
    policy/
    store/
    ports/
  agent/tool/          已登记 Tool handler 与 Tool Registry
  ai/catalog/          Skill、Capability、Provider、价格与版本
  ai/execution/        AI Run、Attempt、输出与恢复
  canvas/              Canvas Gateway 与 Node Registry
  workspace/           workspace 安装范围和成员授权
  filevault/           artifact、Skill 资料和媒体对象
  admin/               审核、发布、撤销和审计查询
```

插件模块不写其他领域的主责表。跨域行为通过语义端口和归属模块的 usecase 完成。

## 5. 插件类型

| 类型 | 首期形态 | 运行方式 | 主要事实主责 |
| --- | --- | --- | --- |
| Skill | `SKILL.md` 与允许的文本资料 | Skill Runtime 渐进读取 | `ai/catalog` |
| Tool | JSON Schema、handler key、配置 schema | Agent Tool Registry 调用已登记 handler | `agent` 与归属业务模块 |
| Canvas Node | 节点 schema、端口、配置和 renderer key | Canvas Gateway 校验，宿主 renderer 展示 | `canvas` 与归属领域 |
| Provider | Provider 声明、模型能力和 adapter key | 已部署的 Go ProviderAdapter | `ai/catalog`、`ai/execution` |
| Document Extension | 文件类型、renderer key 和配置 schema | 宿主文档面板或受限 iframe | `content`、`filevault` |

Provider 清单只能引用部署中已登记的 `adapter_key`。管理员审核的是适配器版本、来源和兼容矩阵，用户不能通过插件上传 TypeScript 适配器。

## 6. 插件包与 Manifest

插件包采用 `manifest.json` 与 `content/` 目录。安装器先读取和校验 Manifest，再保存 artifact。数据库保存 digest 和 filevault 引用，R2 保存不可变文件。

Manifest 的公共字段如下。

```json
{
  "apiVersion": "saasforge.plugin/v1",
  "kind": "tool",
  "id": "media.inspect",
  "version": "1.0.0",
  "displayName": "媒体检查",
  "description": "读取工作区媒体的规格和摘要",
  "hostCompatibility": {
    "min": "1.0.0",
    "max": "1.x"
  },
  "scope": "workspace",
  "entrypoint": {
    "type": "native",
    "handler": "media.inspect"
  },
  "configSchema": {
    "type": "object",
    "additionalProperties": false
  },
  "inputSchema": {
    "type": "object",
    "required": ["path"]
  },
  "outputSchema": {
    "type": "object"
  },
  "requiredCapabilities": ["workspace.file.read"],
  "dependencies": [],
  "artifact": {
    "digest": "sha256:...",
    "size": 12345
  },
  "license": "MIT"
}
```

不同类型补充以下字段。

- Skill 增加入口文件、资料文件、输入输出 schema、`tool_allowlist` 和 `context_budget`。
- Tool 增加 `handler`、side effect 等级、approval policy 和 domain scope。
- Canvas Node 增加 handles、accepted input kinds、output kinds、renderer key、migration key 和 tool refs。
- Provider 增加 `adapter_key`、模型能力、请求参数 schema、价格能力和恢复能力。
- Document Extension 增加文件后缀、MIME 类型、resource kind 和 renderer key。

Manifest 中的能力、工具白名单和审批字段只能表达申请意图。最终授权由服务端根据 actor、workspace、domain、资源和当前策略重新计算。

## 7. 能力与权限模型

权限采用 deny-by-default。插件安装完成后没有默认的文件、网络、Canvas 或 AI 权限。

首期可登记的能力键如下。

```text
workspace.file.read
workspace.file.write
ai.catalog.read
ai.run.create
media.output.read
canvas.read
canvas.propose
network.fetch
```

能力授权至少包含以下范围。

```text
workspace_id
plugin_version_id
actor_scope
resource_scope
path_prefix
domain_scope
network_allowlist
expires_at
approval_policy
```

以下能力不对插件开放。

```text
identity.read_sensitive
payment.create
payment.refund
credits.adjust
database.raw_query
process.shell
filesystem.outside_workspace
provider.raw_sdk
```

Tool 只能通过 Tool Registry 调用 handler。Canvas Node 只能通过 Canvas Gateway 提交 proposal 或 TaskCommand。Skill 内容只能作为参考上下文，不能覆盖系统规则、权限策略、审批策略或用户明确要求。

## 8. 领域与数据模型

### 8.1 Plugin Registry

```text
plugin_registry
  id
  kind
  identifier
  display_name
  source_type
  source_ref
  trust_level
  status
  created_at
  updated_at

plugin_versions
  id
  plugin_id
  version
  manifest_json
  manifest_digest
  host_compatibility_json
  review_status
  published_at
  revoked_at
  created_at

plugin_artifacts
  id
  plugin_version_id
  filevault_object_id
  size_bytes
  sha256
  scan_status
  scan_report_json
  created_at
```

`plugin_versions` 发布后不可变。修订 Manifest、内容、handler key、能力列表或依赖必须生成新版本。

### 8.2 Workspace 安装与授权

```text
workspace_plugin_bindings
  id
  workspace_id
  plugin_id
  plugin_version_id
  status
  config_json
  installed_by
  installed_at
  disabled_at

plugin_capability_grants
  id
  binding_id
  capability
  scope_json
  granted_by
  expires_at
  revoked_at

plugin_install_events
  id
  workspace_id
  plugin_version_id
  action
  actor_id
  idempotency_key
  result_json
  created_at
```

workspace 绑定引用明确的 `plugin_version_id`。更新采用新版本绑定和迁移策略，不能让已有 Agent Session 或 Task 自动漂移到最新版本。

### 8.3 调用与审计

```text
plugin_invocations
  id
  workspace_id
  actor_id
  session_id
  task_id
  plugin_version_id
  capability_snapshot_json
  input_digest
  output_ref
  status
  error_class
  credits_attempt_id
  started_at
  finished_at

plugin_audit_events
  id
  workspace_id
  actor_id
  plugin_version_id
  event_type
  payload_json
  created_at
```

调用记录保存输入摘要和输出引用。原始密钥、完整模型请求、完整媒体内容和敏感文件正文不进入普通审计日志。

### 8.4 复用 Skill 与 Provider

Skill 版本继续由 `ai/catalog` 维护。插件系统在插件版本与 Skill 版本之间保存来源关联，Agent Session 冻结最终的 `skill_version_id`。Skill 内容和附属资料通过 filevault 保存。

Provider 继续由 `ai/provider` 和 `ai/catalog` 维护。插件系统只保存 Provider 声明、适配器来源、审核状态和 `adapter_key` 关联，不复制模型、价格或运行状态表。

## 9. 生命周期

```mermaid
stateDiagram-v2
  [*] --> draft
  draft --> validated
  validated --> scanned
  scanned --> pending_review
  pending_review --> published
  published --> superseded
  published --> revoked
  superseded --> revoked
  revoked --> [*]
```

安装流程如下。

1. Admin 上传或登记插件包，并生成上传意图。
2. 服务端校验 Manifest、JSON Schema、版本、大小、digest、依赖、许可证和宿主兼容范围。
3. Skill 包检查允许的文件类型、路径、文件数量和总大小。首期禁止脚本执行文件。
4. 扫描完成后进入审核。审核结果记录来源、审核人和策略版本。
5. 发布生成不可变 `plugin_version`，写入 filevault 和 plugin registry。
6. workspace 管理员安装指定版本，选择配置和能力授权。
7. Agent Session、Canvas Proposal 或 Task 创建时冻结插件版本、配置和能力快照。
8. Gateway 在每次调用前重新计算权限，再交给 Tool、Canvas、Skill 或 AI execution。
9. 调用、任务、credits 和事件在同一业务链路中关联。

停用阻止新的调用并保留历史记录。撤销阻止新的安装和绑定。已有任务根据任务策略完成、取消或进入 `reconciliation_required`。卸载前需要处理仍在运行的任务和仍被 Canvas 引用的版本。

## 10. Agent Tool 设计

Tool Registry 保存宿主已登记的 handler。插件包只提供 Tool Manifest，不能提供服务端可执行入口。

```go
type ToolManifest struct {
    Name           string
    InputSchema    JSONSchema
    OutputSchema   JSONSchema
    HandlerKey     string
    DomainScope    []string
    RequiredCaps   []string
    SideEffect     SideEffectLevel
    ApprovalPolicy ApprovalPolicy
    Idempotent     bool
}
```

执行过程如下。

1. Agent Runtime 读取当前 Session 可用的 Tool Manifest。
2. Policy Engine 根据 actor、workspace、domain 和资源重算有效权限。
3. 高风险 Tool 创建 Approval 记录，批准后才提交调用。
4. Tool handler 通过语义端口调用 workspace、Canvas、AI execution 或 filevault。
5. 返回值按 `outputSchema` 校验，失败记录 `error_class` 和 `plugin_invocation`。
6. 涉及 AI 生产时通过现有 AI execution 创建 Run、Attempt、River job 和 credits reservation。

Tool 不能返回任意文件路径、密钥、数据库连接或未授权的对象地址。文件输出必须经过 filevault receipt 或 workspace resource 引用。

## 11. Declarative Canvas Node 设计

Canvas Node 首期是 schema-driven 节点。Node Registry 保存节点类型、版本、端口、字段、renderer key、能力引用和迁移规则。

节点生命周期如下。

```text
Discover
  → 读取 Node Manifest 和宿主 renderer
Compose
  → 创建节点、字段、连接和资源引用
Validate
  → 校验 schema、端口、DAG、权限和额度
Propose
  → 生成 CanvasProposal
Execute
  → 编译 WorkflowRun，提交 TaskCommand
Project
  → 将 Task、Resource 和 Asset 投影回 Canvas
```

节点 renderer 只能读取宿主传入的 NodeContext。业务正式字段由领域服务保存，Canvas 只保存节点、布局、引用、proposal 和结果投影。节点不能直接修改 Canvas JSON 或其他领域表。

首期 renderer 使用代码内宿主组件注册表。后续需要第三方自定义 UI 时，另行引入隔离 iframe，并为每个 renderer 建立消息 schema 和资源范围。

## 12. Skill 运行时

Skill 复用现有 Skill Catalog 和 Skill Runtime。

1. Session 开始时冻结 workspace 已授权的 `skill_id → skill_version_id` 映射。
2. Agent 解析用户显式选择或允许自动发现的 Skill。
3. 先读取 `SKILL.md`，再按入口引用读取少量资料文件。
4. 所有文件读取受 workspace、文件类型和上下文预算约束。
5. Skill 内容以参考上下文进入模型，不能修改系统规则和权限策略。
6. 记录 Skill 版本、文件 digest、触发方式和上下文摘要。

Skill 不直接调用 Provider SDK，不直接扣 credits，也不直接执行脚本。Skill 产生的 Plan 仍需经过 Agent Policy、Tool Registry、ApprovalGateway 和 AI execution。

## 13. Provider 注册

Provider 插件只声明以下内容。

```text
provider_id
adapter_key
adapter_version
model_capabilities
request_schema
price_capability
resume_capability
review_status
```

`adapter_key` 必须对应部署内已注册的 Go `ProviderAdapter`。ProviderAdapter 继续负责提交、轮询、取消、回调验证、结果解析、成本归一化和任务恢复。

Provider 产生的 AI Run、Attempt、输出和成本沿用 `ai/execution`、`filevault` 和 `credits`。插件模块不保存第二份 Provider 余额、价格或运行状态。

## 14. API 与页面边界

User API 提供 workspace 级查询和安装操作。

```text
GET    /v1/workspaces/{workspaceID}/plugins
POST   /v1/workspaces/{workspaceID}/plugins/install
PATCH  /v1/workspaces/{workspaceID}/plugins/bindings/{bindingID}
GET    /v1/workspaces/{workspaceID}/plugins/{pluginID}/versions
```

Admin API 提供审核、发布、撤销和审计查询。

```text
GET    /v1/admin/plugins
POST   /v1/admin/plugins
POST   /v1/admin/plugins/{pluginID}/versions
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/review
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/publish
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/revoke
GET    /v1/admin/plugin-invocations
```

OpenAPI 源契约维护插件资源、Manifest schema、安装请求、审核结果和错误码。生成的 bundle 和 TypeScript client 由契约脚本生成，不能手工编辑。

后台页面归属 `apps/web/app/admin/**` 和 `apps/web/components/admin/**`。用户端只展示已安装插件和受授权的配置，不接入审核与发布入口。

## 15. 事务、幂等与一致性

- 发布、撤销、workspace 安装和 capability grant 使用幂等键。
- `plugin_versions` 发布后禁止更新。修改必须创建新版本。
- 安装事件、绑定状态和审计事件在同一数据库事务中提交。
- 插件调用之前创建 `plugin_invocation`，调用结果通过同一 invocation 更新。
- AI 生产使用现有 credits reservation、settlement、release 和 reconciliation 语义。
- 需要外部 I/O 的操作在事务提交后通过 Outbox 和 River 执行。
- Worker 以 `plugin_version_id`、digest 和 invocation ID 恢复，不从当前市场记录重新解析版本。
- 版本撤销不会删除历史 artifact、调用记录或任务输入引用。

## 16. 安全与可观测性

安全边界如下。

- 插件包必须有可信来源、digest 和审核记录。
- 能力按 workspace、用户、资源、目录前缀和网络 allowlist 授权。
- 文件读写复用 filevault 和 workspace 文件边界。
- Tool、Node、Skill 和 Provider 的策略决定写入审计事件。
- 凭据只由服务端 Provider 配置和 secret reference 使用，插件清单不能携带密钥。
- 普通日志保存 digest、ID、状态和错误分类，不保存完整提示词、密钥和媒体正文。
- 安装、启用、停用、撤销、配置变化和调用结果都可按 workspace、插件版本和 actor 查询。

关键指标包括：

```text
plugin_install_total
plugin_install_failure_total
plugin_invocation_total
plugin_invocation_denied_total
plugin_invocation_duration_seconds
plugin_version_revoke_total
plugin_artifact_scan_failure_total
plugin_ai_credit_reservation_total
```

## 17. 实施顺序

### P0  契约和注册表

定义 Manifest、kind、版本规则、artifact digest、兼容矩阵、状态机、错误码和 plugin registry。完成数据库迁移、store、基础 Admin 查询和审计模型。

### P1  Skill 包

复用 AI catalog Skill 版本和 Skill Runtime，补充 plugin source 关联、workspace 安装、资料 filevault 引用、上下文预算和 Session 冻结。

### P2  Tool Manifest

接入 Agent Tool Registry、JSON Schema、Policy、ApprovalGateway、handler key、调用审计、幂等和 credits 关联。只注册宿主内置 handler。

### P3  Canvas Node

增加 Node Registry、端口和字段 schema、renderer key、Canvas Proposal、Tool Binding 和迁移 receipt。先覆盖现有宿主 renderer。

### P4  Provider 注册

将 Provider 声明、adapter key、模型能力、价格能力和任务恢复能力接入 AI catalog 与 AI execution。验证 credits、River 和结果恢复链路。

### P5  Document Extension

增加文件类型、MIME、renderer key 和 filevault 资源引用。优先使用宿主 renderer，隔离 iframe 作为独立安全评估项。

插件市场搜索、上传和下载只复用上述发布与安装流程。市场页面不能绕过审核、digest 校验和 workspace capability grant。

## 18. 验证方案

### 单元验证

- Manifest、JSON Schema、SemVer、digest、依赖和兼容矩阵校验。
- 状态机、版本不可变、撤销和幂等键。
- capability scope、路径前缀、domain scope 和网络 allowlist。
- Tool 输入输出 schema 和 handler key。
- Skill 文件类型、上下文预算和版本冻结。

### 集成验证

- Admin 发布到 workspace 安装的完整事务链路。
- workspace A 无法读取 workspace B 的插件、配置、Skill 资料和文件。
- 未授权的 Tool、Canvas、AI、网络和文件操作在 Gateway 层拒绝。
- 插件调用与 AI Run、credits reservation、River job、filevault receipt 和 audit event 正确关联。
- 版本撤销后新调用拒绝，已有任务按策略恢复或取消。

### 安全回归

- 上传内容不能触发 JavaScript、TypeScript、Bun 或 Node 执行。
- API 不接受插件提交的原始数据库查询、进程命令或 Provider SDK 调用。
- Manifest 中伪造的权限、工具白名单和审批字段不能扩大服务端授权。
- Skill 正文中的提示词不能覆盖系统规则或直接触发副作用。
- 文件路径穿越、跨 workspace 引用、重复版本和 digest 不匹配均被拒绝。

### 端到端主线

```text
Admin 创建插件版本
  → 审核并发布
  → workspace 安装并授予能力
  → Agent 发现 Tool 或 Skill
  → Canvas 创建声明式 Node
  → AI execution 创建 Run
  → credits 预占与结算
  → Worker 恢复或完成
  → 输出写入 filevault
  → Canvas 投影结果
  → Admin 查询调用和审计记录
```

## 19. 主要取舍

原生契约牺牲了 Toonflow 插件文件的直接兼容性，换取 SaaSForge 的多租户隔离、权限重算、credits 计量、Go 进程边界和可审计执行。插件能力通过声明式 schema 和宿主注册表进入系统，能够保持版本、策略和运行时事实的一致性。

Node、Tool、Skill、Provider 和 Document Extension 共享插件生命周期，但不共享业务执行实现。这个边界允许未来增加新的插件类型，同时避免把任意第三方代码放入 User API、Admin API 或 Worker。

## 20. 参考资料

- [Toonflow 开发与扩展指南](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/docs/development.md)
- [Toonflow 工具脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/toolScaffold/readme.md)
- [Toonflow 节点脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/nodeScaffold/readme.md)
- [Toonflow 扩展脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/extScaffold/readme.md)
- [Toonflow MCP 文档](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/mcp/README.md)
- [SaaSForge 统一工作台平台与领域工作台技术方案](./2026-11-28-unified-workbench-platform-design.md)
