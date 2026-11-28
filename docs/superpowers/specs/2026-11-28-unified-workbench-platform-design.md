# 统一工作台平台与领域工作台技术方案

## 1. 文档状态

本文档是统一工作台平台和 SaaSForge 原生插件系统的架构设计方案，面向短剧、电商和门店营销工作台。

方案基于 SaaSForge 当前的 Next.js、Gin User/Admin API、Go Worker、PostgreSQL、River、R2、credits、AI catalog 和 filevault 基线，同时吸收 Toonflow 在节点化生产、结构化 Canvas Tools、Agent 画布桥接、插件节点和媒体任务绑定方面的实现经验，以及 open-ai-canvas 在 Agent Runtime、审批、工具治理、Canvas 操作、事件回放和本地恢复方面的实现经验。

插件采用 SaaSForge 自有声明式契约。插件包可以声明 Skill、Tool、Canvas Node、Provider 或 Document Extension，但不能上传并执行任意远程 JavaScript、TypeScript 或 Provider SDK。

本文档描述目标架构、稳定边界、协议、持久化、执行流程、插件治理、迁移路径和验收要求。它不表示相关能力已经在 SaaSForge 当前环境启用。

## 2. 设计结论

首期采用模块化单体。

- PostgreSQL 是跨进程业务事实源。
- Outbox 负责事务提交后的事件和任务投递。
- River 负责 Worker 调度、租约和唤醒。
- R2 负责 Asset 和大对象存储。
- Agent Runtime 负责模型循环和工具调用编排。
- Go 平台服务负责权限、审批、计费、持久化和副作用。
- plugin 模块负责插件清单、版本、artifact、审核、workspace 安装、能力授权、调用记录和审计。
- 插件复用现有 Agent、Canvas、AI catalog、AI execution、workspace、filevault、queue、credits 和 telemetry，不创建第二套 Skill、Canvas 或 Provider 执行层。
- Canvas 采用服务端版本裁决加浏览器本地草稿恢复。
- 短剧、电商和门店营销通过领域适配器接入共享平台。

四个稳定边界形成以下依赖方向。

~~~mermaid
flowchart TB
  Shell[统一工作台外壳] --> Agent[Agent 会话与决策]
  Shell --> Canvas[Canvas 文档与编辑]
  Shell --> DomainUI[领域工作台视图]

  Agent --> Context[上下文 / Skill / Memory / Policy]
  Agent --> Plan[Plan / Decision / Approval]
  Plan --> TaskGateway[Task Command Gateway]
  Canvas --> CanvasGateway[Canvas Operation Gateway]

  TaskGateway --> Runtime[共享生产运行时]
  Runtime --> Task[Task / Step / Attempt]
  Runtime --> Billing[Billing / Credits]
  Runtime --> Outbox[Transactional Outbox]
  Outbox --> River[River Worker]
  River --> DomainExecutor[Domain Executor]
  River --> Provider[Provider Adapter]

  DomainExecutor --> Drama[短剧领域服务]
  DomainExecutor --> Commerce[电商领域服务]
  DomainExecutor --> StoreMarketing[门店营销领域服务]

  Provider --> Resource[Resource / Asset]
  DomainExecutor --> Resource
  Resource --> R2[(Cloudflare R2)]

  Runtime --> Events[Task Events / Diagnostics]
  Events --> Agent
  Events --> Canvas
  Events --> DomainUI
~~~

## 3. 稳定边界

### 3.1 Agent 负责理解、规划和决策

Agent 处理用户意图、上下文选择、计划生成、工具选择、审批建议和结果解释。

Agent 的可调用面限定为版本化 Gateway。

- ContextGateway
- CapabilityGateway
- ResourceQueryGateway
- TaskCommandGateway
- CanvasCommandGateway
- ApprovalGateway

Agent 输出结构化 Plan、Decision 和 Command。Agent 运行时不能直接访问数据库、R2、Provider SDK 或领域表。

### 3.2 共享生产运行时负责可靠执行

运行时处理通用 Task、Step、Attempt、租约、Worker、Provider、取消、重试、恢复、事件和计费结算。

运行时携带 domain_key、domain_ref 和 resource_ref，并通过 DomainExecutor 解释领域参数。运行时不拥有短剧或电商的业务不变量。

### 3.3 领域服务负责业务状态

短剧领域服务维护项目、剧本、剧集、场次、角色、镜头、审片和交付状态。

电商领域服务维护商品、SKU、素材变体、活动、详情页、渠道发布和投放状态。

门店营销领域服务维护门店、区域、活动、投放计划和门店渠道状态。

领域服务通过 TaskTemplate、DomainExecutor、DomainCanvasAdapter 和语义查询端口接入平台。

### 3.4 Canvas 负责文档、人工编辑和结果呈现

Canvas 保存文档、节点、布局、资源引用、Task 绑定、操作历史和展示状态。

Canvas 使用领域适配器进行业务校验。短剧和电商的正式业务字段由领域服务保存，Canvas 保存引用、草稿和呈现结构。

## 4. 目标代码结构

SaaSForge 当前采用 feature vertical 和模块内 usecase。新增平台能力沿用这一约束。

~~~text
backend/internal/
  agent/
    domain/
    usecase/
    planner/
    tool/
    policy/
    approval/
    memory/
    store/
    ports/
  canvas/
    domain/
    usecase/
    schema/
    operation/
    binding/
    store/
    ports/
  task/
    domain/
    usecase/
    store/
    ports/
  resource/
    domain/
    usecase/
    store/
    ports/
  asset/
    domain/
    usecase/
    store/
    ports/
  event/
    domain/
    store/
    ports/
  drama/
  commerce/
  storemarketing/
  ai/catalog/
  ai/execution/
  queue/
  filevault/
  credits/
  plugin/
    domain/
    usecase/
    manifest/
    policy/
    store/
    ports/
  httpapi/user/agent/
  httpapi/user/canvas/
  httpapi/user/tasks/
  bootstrap/
  platformruntime/
~~~

平台模块之间通过语义端口通信。领域根包不导入 Gin、SQL 类型或供应商 SDK。

## 5. Agent、Canvas 与生产编排

### 5.0 四条链路的统一协议

本方案把节点化生产流程、结构化 Canvas Tools、Agent 画布桥接、插件节点和媒体任务绑定组织成一条可审阅、可恢复的生产链路。

~~~text
用户意图
  -> Context Snapshot
  -> Agent PlanProposal
  -> CanvasProposal
  -> Policy / Approval
  -> Canvas Commit
  -> Workflow Compile
  -> Task / Step / Attempt
  -> Resource / Asset Materialize
  -> Canvas Projection
  -> Domain State Projection
~~~

CanvasProposal 表达用户可见的生产计划和文档变化。WorkflowRun 表达一次冻结后的执行图。Task、Step 和 Attempt 表达实际执行事实。三者通过 proposal_id、workflow_run_id、task_id 和 binding_id 建立 lineage。

节点图可以表示短剧分镜、电商素材生产和门店营销内容编排。节点语义由领域适配器解释，平台只负责图结构、版本、权限、操作回执和执行绑定。

#### 5.0.1 结构化 Canvas Tools

Agent 只能调用版本化 CanvasToolManifest。工具按 Read、Mutate、Layout、NodeTool、Proposal、Commit 和 Media 分类。Read 工具支持 projection、cursor、page budget、scan budget 和 continuation。Mutate 工具统一携带 mutationId、documentId、baseRevision、before 和 expected。

工具调用顺序固定为读取当前文档、节点类型、真实端口、资源绑定和领域摘要，随后进行权限、schema、版本和领域校验，最后由 CanvasCommandGateway 以事务方式写入 operation、snapshot、event 和 outbox。Agent、插件和浏览器不能直接修改 Canvas JSON。

#### 5.0.2 Agent 画布桥接

AgentCanvasBridge 负责绑定 session、turn、workspace、document、client 和当前 revision。Agent 先创建 CanvasProposal，再请求 preview、observe、check 和 approval，最后提交 apply。浏览器桥接只负责 Vue Flow 渲染、插件 UI、viewport、媒体 poster 和本地 journal。

服务端事件使用统一 event envelope，至少包含 event_id、sequence、session_revision、actor、timestamp、causation_id、correlation_id 和 payload digest。SSE 通过 Last-Event-ID 重连，WebSocket 只传递 Presence 和临时交互状态。

#### 5.0.3 插件节点和媒体绑定

Node Registry 负责节点类型、版本、renderer、schema、handles、data types、resource kinds、tool refs、capability refs 和 domain scope。插件以不可变 manifest 注册，停用后保留 raw node data 和安全占位节点。

媒体节点使用 GenerationSpec 和 MediaBinding。run_generation 只创建 TaskCommand。Task、Step 和 Attempt 完成后，由 TaskContinuation 按绑定版本依次物化 Resource、Asset、领域引用和 Canvas projection。Task 成功不直接等于节点已经完成。

#### 5.0.4 统一不变量

1. Canvas proposal 未提交时不能改变正式文档 revision。
2. Canvas revision 变化后，旧 proposal、cursor 和 approval 按策略失效。
3. Agent 不能绕过 CanvasCommandGateway 写正式 Canvas。
4. run_generation 必须先创建 Task 和 credits hold。
5. Provider unknown 不能直接重试造成重复扣费。
6. 插件失效不能删除已有节点和边。
7. Canvas 投影失败时保留可重试的 continuation 记录。

以下 5、6、7 节分别维护 Agent Runtime、节点化 Canvas 和共享生产运行时的详细实现。它们共同遵守本节定义的协议和事实主责。

### 5.1 Agent 数据模型

~~~text
agent_sessions
agent_messages
agent_turns
agent_plans
agent_plan_steps
agent_decisions
agent_tool_calls
agent_approvals
agent_memories
agent_events
agent_checkpoints
~~~

关键字段包括：

~~~text
workspace_id
actor_id
domain_key
surface
policy_snapshot
session_revision
sequence
status
input_hash
idempotency_key
created_at
updated_at
~~~

Agent Turn 状态如下。

~~~text
queued
running
waiting_tool
waiting_approval
succeeded
failed
canceled
~~~

Plan 和 Task 具有不同职责。

- Plan 是 Agent 提出的方案和决策记录。
- Task 是生产运行时接收后的执行事实。
- Plan revision 变化会使旧审批失效。
- 重新生产创建新 Task，并通过 parent_task_id 保留 lineage。

### 5.2 Agent 一轮执行流程

~~~mermaid
sequenceDiagram
  participant U as 用户
  participant API as Agent API
  participant C as Context Builder
  participant M as Planner Model
  participant P as Policy Engine
  participant A as Approval
  participant T as Task Runtime
  participant V as Canvas

  U->>API: 发送消息
  API->>C: 读取工作区、领域、Canvas、资源和任务摘要
  C-->>API: Context Snapshot
  API->>M: 请求结构化 PlanProposal
  M-->>API: PlanProposal
  API->>P: 校验权限、能力、额度和风险
  P-->>API: 自动批准或等待审批
  API->>A: 创建审批记录
  A-->>API: 批准
  API->>T: 提交 Task Command
  API->>V: 提交 Canvas Proposal
  T-->>API: TaskEvent
  API-->>U: 返回计划、任务和结果引用
~~~

### 5.3 Context Builder

Context Builder 在每次模型轮次前构建有限上下文。

- 当前用户和 workspace 权限
- 当前领域摘要
- Canvas 当前 revision、选中节点和绑定引用
- 相关 Resource、Asset 和 Task
- 已发布 Skill 版本
- 经过筛选的 Memory
- 最近的 AgentEvent、TaskEvent 和 CanvasEvent

上下文采用来源和版本标记。

~~~text
context_item_id
source_type
source_id
source_revision
content_digest
scope
expires_at
~~~

模型只读取结构化摘要和可重读引用。大文本、媒体二进制和完整历史不直接进入 Prompt。

### 5.4 PlannerModel

PlannerModel 通过独立端口调用模型。

~~~go
type PlannerModel interface {
    Plan(ctx context.Context, input PlannerInput) (PlanProposal, error)
}

type PlanProposal struct {
    PlanID          string
    DomainKey       string
    Intent          string
    Steps           []PlanStep
    InputRefs       []Reference
    PolicySnapshot  PolicySnapshot
    CostEstimate    CostEstimate
    ApprovalReasons []string
}
~~~

规划能力使用 AI catalog 注册的 agent.plan、agent.summarize 和 agent.extract_facts 等 capability。

规划调用单独计量。生产任务调用继续使用 AI execution 和 ProviderAdapter。

模型输出经过 JSON Schema、能力注册表、权限和业务校验。

- domain_key 必须已注册。
- task_type 必须已注册。
- 输入引用必须属于当前 workspace。
- Step 依赖不能成环。
- 预计额度必须满足当前策略。
- 工具必须属于当前 session scope。
- 高风险动作必须创建 approval。

### 5.5 Tool Registry

~~~go
type ToolManifest struct {
    Name           string
    HandlerKey     string
    InputSchema    Schema
    OutputSchema   Schema
    RequiredCaps   []string
    Permission     string
    DomainScope    []string
    SideEffect     SideEffectLevel
    ApprovalPolicy ApprovalPolicy
    Idempotent     bool
}
~~~

工具分为以下类别。

| 类别 | 示例 | 典型行为 |
|---|---|---|
| Control | ask_user、plan_update | 修改会话控制状态 |
| Read | read_context、read_task、list_assets | 读取事实 |
| Write | canvas.propose、resource.update | 写入文档或结构化对象 |
| Media | generate_media、publish_channel | 创建收费或外部副作用 |
| Prepare | inspect_image、estimate_cost | 创建临时结果或报价 |

每次 Tool Call 保存：

~~~text
tool_call_id
plan_id
input_hash
idempotency_key
actor
status
result_ref
error_class
created_at
~~~

高风险工具通过 ApprovalGateway 执行。工具策略不能只依赖模型传入的权限声明，服务端根据 session、workspace、domain 和当前资源重新计算 scope。

### 5.6 Skill 与 Memory

Skill 复用 AI catalog 的发布机制。Skill manifest 包括：

~~~text
skill_version
domain_scope
prompt_template
input_schema
output_schema
tool_allowlist
approval_policy
pricing_policy
~~~

Skill 内容作为参考上下文进入模型，不能覆盖系统规则、权限策略和工具安全规则。

Memory 首期使用 PostgreSQL JSONB 和全文检索。

~~~text
memory_id
workspace_id
user_id
domain_key
fact
source_ref
confidence
sensitivity
expires_at
status
~~~

Agent 只能提出 memory.propose。Memory 写入通过用户确认或策略批准完成，并保留来源和审计。

#### 5.6.1 Skill Library 与 Skill Runtime

Skill 是可复用的领域方法、创作框架、质量检查和输入输出约定。它描述 Agent 应该怎样理解和组织工作，不直接代表一个模型能力、供应商调用或业务状态迁移。

| 对象 | 负责的问题 | 典型例子 |
|---|---|---|
| Skill | 怎样思考、怎样组织方法和质量门槛 | 三幕式短剧、角色设计、广告导演思路、分镜方法 |
| Capability | 系统能够产出什么结果 | 文生图、图生视频、语音合成、文案生成 |
| Workflow | 生产阶段如何编排以及怎样处理依赖 | 剧本 → 分镜 → 关键帧 → 视频 → 审片 |
| Tool | Agent 可以请求哪些受控副作用 | 读取素材、创建任务、写入画布、请求审批 |
| Provider | 哪个外部执行方完成能力调用 | OpenRouter、Replicate、fal.ai 或其他供应商 |
| Canvas | 文档、人工修改和结果呈现如何保存 | 世界观文档、分镜板、商品素材板 |

目标对象关系如下。每次 Agent 调用和生产任务都引用不可变的 `skill_version_id`，不能在运行过程中漂移到最新版本。

~~~text
skill_definitions
  skill_id
  code
  category
  domain_scope
  status

skill_versions
  skill_version_id
  skill_id
  version
  manifest_json
  content_digest
  source_ref
  review_status

skill_packages
  skill_version_id
  path
  kind
  mime_type
  size
  sha256

skill_grants
  workspace_id
  user_id
  skill_id
  skill_version_id
  agent_mode
  installed_at

skill_invocations
  invocation_id
  session_id
  skill_id
  skill_version_id
  trigger
  selected_files_json
  context_digest
  provenance_json
~~~

技能版本的 manifest 至少包括以下字段。`tool_allowlist`、`approval_policy` 和 `pricing_policy` 是声明性元数据，最终策略由服务端根据会话、工作区、领域和当前资源重新计算。

~~~text
skill_id
skill_version_id
code
category
domain_scope
display
description
trigger_aliases
agent_mode
content_files
input_schema
output_schema
capability_refs
workflow_refs
tool_allowlist
approval_policy
context_budget
source_type
source_url
source_ref
source_commit
content_digest
license
review_status
~~~

首期技能库按短剧影视、电商营销、创意设计、社交内容和其他分类组织。分类用于发现、推荐和权限管理，不参与执行授权。技能详情需要展示适用场景、输入要求、示例产物、版本、来源和审核状态。

Agent 支持显式和自动两种使用方式。Composer 将用户输入中的 `@[skill:id]`、`@技能名` 或 `/技能名` 解析为稳定的技能 ID，界面选择器始终提交稳定 ID。`manual` 技能只能在用户点名或显式选择时使用，`auto` 技能才允许 Agent 在本轮已安装目录内检索和推荐。显式选择优先于自动发现，同名技能按稳定 ID 和当前工作区授权消歧。

技能运行时采用会话级冻结和渐进披露。

1. 会话开始时冻结用户、工作区和领域可用的 `skill_id → skill_version_id` 映射。
2. 解析显式点名或 Agent 的技能检索结果，并检查技能已安装、已发布、未停用且属于当前授权范围。
3. 先读取 `SKILL.md`，再根据当前任务从入口明确引用的文本文件中选择少量相关文件。
4. 对每个技能和本轮总上下文设置字符预算，文本文件超限截断，脚本、二进制和媒体文件不能进入 Agent 上下文。
5. 将技能内容作为不可信参考上下文注入模型。技能正文不能覆盖系统规则、权限边界、工具安全策略或用户明确要求。
6. 记录技能版本、文件路径、文件哈希、内容摘要和触发方式，形成可回放的 `SkillContextSnapshot`。

技能内容只影响 Agent 的理解和计划。Agent 生成的 Plan 仍需经过输入校验、能力校验、工具策略、审批和额度预估，再由共享生产运行时创建 Task、WorkflowRun 和 Attempt。Skill 本身不直接扣 credits，也不能直接调用 Provider SDK。

GitHub 社区技能采用后端导入和不可变版本。导入状态使用以下状态机。

~~~text
requested → fetched → validated → scanned → pending_review → installed
                                  ↘ sync_failed
installed → superseded
~~~

默认解析为提交号并保存 `source_commit` 和 `content_digest`。自动更新必须产生新版本、重新校验和重新审核，历史版本继续可供已完成任务回放。服务端只允许公开 HTTPS GitHub 地址或经配置允许的来源，校验路径穿越、软链接、文件数量、单文件大小和总包大小。Agent 只能读取允许的文本文件，绝不执行技能包中的脚本。用户自助安装是否开放由平台 feature flag 和审核策略控制，不能把客户端输入的 URL 直接交给 Agent Runtime。

`open-ai-canvas` 同时提供两类运行路径。Composer 路径把点名技能转换为有预算的 linked context，Agent 工具路径则通过 `skill_search` 返回命中的技能卡和文件路径，再用 `skill_read_file` 渐进读取正文。统一工作台应保留这两种模式的差异。短对话可以直接注入少量上下文，长任务和复杂技能包优先使用检索和渐进披露。

技能正文中出现的 `load_skill` 或 `deload_skill` 只能先视为方法层语义，不能自动当成可执行工具。若技能之间存在真实依赖，应在 manifest 中声明 `required_skills` 或 `workflow_refs`，由服务端解析授权和版本后加载，避免文档文字绕过工具注册和权限校验。

### 5.7 Agent Runtime

吸收 open-ai-canvas 的 Go Bridge 和独立 Node Runtime 机制。

- Go 进程创建一次性 bridge token。
- Node 进程只处理模型循环、JSONL 会话和工具请求。
- Go 进程负责工具执行、审批、任务、计费和事件。
- 每轮使用独立运行目录。
- 运行目录不使用服务端长期数据目录。
- 远程 Agent 失败后保持原状态，避免切换到另一执行路径造成双执行。
- Agent 运行状态使用 checkpoint 和 event journal 恢复。

## 6. 节点化 Canvas 与插件节点

### 6.0 节点图到生产任务的编译边界

Canvas 是可审阅的生产图和人工编辑文档。业务正式事实由领域服务维护，Canvas 保存节点、布局、引用、proposal 和结果投影。

~~~text
Discover
  -> 读取 Node Registry、节点工具、端口和能力
Compose
  -> 创建节点、字段、连接、Frame 和资源绑定
Validate
  -> 检查 DAG、端口、能力、权限、额度和领域不变量
Approve
  -> 生成 CanvasProposal，展示影响、任务数量和费用
Execute
  -> 编译 WorkflowRun，创建 Task / Step / Attempt 并物化结果
~~~

流程编译器接收冻结的 Canvas revision 和 proposal revision，生成不可变的 WorkflowRun。它将 CanvasNode、Resource、Asset 和领域对象转换成版本化 input binding。执行期间读取绑定快照，不从可变画布实时推断输入。

Node Registry 是平台发现和校验节点的唯一入口。节点 manifest 至少包含 type、version、renderer、schema、handles、acceptedInputKinds、outputKinds、resourceKinds、generationMode、toolRefs、capabilityRefs、domainScope 和 migrations。连接请求必须匹配真实的 from_handle 和 to_handle。

插件运行在受控宿主或沙箱中。插件只能使用宿主提供的 Vue、Vue Flow、基础 UI 和 Node SDK，不能直接写 Canvas JSON、业务表、credits 账本或 Provider SDK。schema 迁移产生新版本和迁移 receipt。插件失效时保留 raw node data，允许用户恢复、替换或导出。

媒体和其他有副作用的节点只能输出 TaskCommand。节点的正式输出通过 Resource、Asset 和 CanvasBinding 回写。Canvas projection、Task 状态和账务状态由事件驱动，节点 renderer 只负责展示。

### 6.1 Canvas 对象模型

Canvas 由平台维护文档和操作协议。业务事实仍由领域服务维护。

~~~text
canvas_documents
  id
  workspace_id
  domain_key
  document_type
  title
  current_revision
  schema_version
  status
  created_by
  updated_by
  created_at
  updated_at

canvas_snapshots
  document_id
  revision
  payload_json
  payload_digest
  created_at

canvas_operations
  operation_id
  document_id
  mutation_id
  revision
  actor_type
  actor_id
  operation_type
  operation_json
  before_json
  expected_json
  result_json
  status
  created_at

canvas_bindings
  document_id
  node_id
  binding_type
  target_type
  target_id
  target_revision
  display_policy

canvas_proposals
  proposal_id
  document_id
  base_revision
  plan_id
  operations_json
  approval_status
  applied_revision
  created_at

canvas_events
  event_id
  document_id
  revision
  event_type
  payload_json
  created_at
~~~

canvas_documents 是文档聚合根。canvas_snapshots 用于快速读取和恢复。canvas_operations 是可审计的操作日志。canvas_bindings 保存节点与 Resource、Asset、Task 或领域对象的引用。

### 6.2 操作协议

客户端、Agent 和领域适配器都提交相同的操作协议。

~~~json
{
  "mutationId": "mut_01J...",
  "documentId": "doc_01J...",
  "baseRevision": 42,
  "operations": [
    {
      "operationId": "op_01J...",
      "type": "node.update",
      "target": {"nodeId": "scene-03"},
      "patch": {"status": "approved"},
      "before": {"status": "draft"},
      "expected": {"status": "draft"}
    }
  ],
  "editProofs": [
    {"nodeId": "scene-03", "leaseId": "lease_01J..."}
  ]
}
~~~

服务端在一个数据库事务中执行以下动作。

1. 校验 workspace、文档权限、schema version 和领域适配器。
2. 校验 mutationId 是否已经成功应用。
3. 校验 baseRevision 是否等于当前版本，或者是否可以按字段安全重放。
4. 校验 before 和 expected，防止覆盖他人或 Agent 的更新。
5. 调用领域适配器检查正式业务字段。
6. 写入 canvas_operations，更新 snapshot 和 current revision。
7. 发布 CanvasEvent 和失效通知。
8. 返回 receipt、newRevision 和被拒绝的操作。

~~~json
{
  "mutationId": "mut_01J...",
  "status": "applied",
  "fromRevision": 42,
  "toRevision": 43,
  "receipt": [
    {"operationId": "op_01J...", "status": "applied"}
  ],
  "documentDigest": "sha256:..."
}
~~~

### 6.3 领域适配器

~~~go
type CanvasDomainAdapter interface {
    ValidateOperations(ctx context.Context, input ValidateCanvasInput) (ValidationResult, error)
    ProjectDomainState(ctx context.Context, input ProjectionInput) (CanvasProjection, error)
    ApplyAcceptedOperation(ctx context.Context, input AcceptedOperation) error
}
~~~

短剧适配器负责镜头、场次、角色和审片状态的合法转换。电商适配器负责商品、SKU、活动、详情页和渠道状态的合法转换。适配器不能把 Canvas 操作直接写入其他领域的数据库表，必须通过领域用例或语义端口完成。

### 6.4 并发、撤销和恢复

- 当前 revision 使用乐观并发控制。
- 相同 mutationId 重试返回原 receipt，保证幂等。
- before 和 expected 不匹配时返回 conflict，同时返回当前字段值和建议 rebase 信息。
- 撤销生成新的反向操作，保留原操作记录。
- 大文档每 N 个 revision 生成 snapshot，恢复时从最近 snapshot 重放增量操作。
- 浏览器使用 localForage 保存未发送 mutation、最后确认 revision 和未确认 receipt。
- 浏览器重新连接后按 mutationId 重放，服务端以 receipt 去重。
- edit lease 用于长时间编辑和 Agent proposal，过期后只能重新获取。

### 6.5 Canvas API 和事件流

Canvas API 使用 HTTP JSON 和 SSE。交互式协作 Presence 使用 WebSocket 或 Redis Pub/Sub，不把 Presence 当作持久化事实。

~~~text
GET    /v1/workspaces/{workspaceID}/canvas/documents
POST   /v1/workspaces/{workspaceID}/canvas/documents
GET    /v1/canvas/documents/{documentID}
GET    /v1/canvas/documents/{documentID}/operations
POST   /v1/canvas/documents/{documentID}/mutations
POST   /v1/canvas/documents/{documentID}/proposals
POST   /v1/canvas/proposals/{proposalID}/approve
POST   /v1/canvas/documents/{documentID}/undo
GET    /v1/canvas/documents/{documentID}/events
WS     /v1/canvas/documents/{documentID}/presence
~~~

SSE 事件至少包含 event_id、document_id、revision、event_type 和 payload_ref。客户端使用 Last-Event-ID 续接。事件缺失时客户端重新读取 snapshot 和操作日志。

### 6.6 前端实现

Canvas 前端拆成基础编辑器和领域渲染器。

~~~text
apps/web/components/canvas/
  CanvasShell
  CanvasViewport
  CanvasNode
  CanvasSelection
  CanvasCommandBus
  CanvasSyncProvider
  CanvasProposalPanel
  CanvasHistoryPanel
  CanvasPresenceLayer
  renderers/
    drama/
    commerce/
    storemarketing/
~~~

CanvasCommandBus 是唯一的本地变更入口。鼠标、快捷键、Agent proposal 和领域按钮都先生成 operation，再进入同步队列。组件不直接修改文档 JSON。

### 6.7 无限画布运行时模型

无限画布需要把持久化内容、个人视图和协作临时状态分开建模。

| 状态 | 内容 | 持久化位置 | 是否进入 Canvas Operation |
|---|---|---|---|
| 文档事实 | nodes、connections、bindings、文档标题和 schema version | canvas snapshot、operation log | 是 |
| 个人视图 | viewport x/y/k、选中节点、面板布局、专注模式 | canvas_view_states 或浏览器本地状态 | 视图命令可选，默认否 |
| 协作临时状态 | 光标、选区预览、拖动预览、在线状态和 Agent 活动 | WebSocket、Redis、内存 TTL | 否 |
| 媒体运行时 | poster、播放器、Blob、访问描述和加载状态 | 浏览器内存和受控缓存 | 否 |

建议新增个人视图表，避免多人同时打开同一画布时互相覆盖视口和选区。

~~~text
canvas_view_states
  document_id
  user_id
  device_id
  viewport_json
  selected_node_ids_json
  panel_layout_json
  focus_mode
  updated_at
~~~

文档节点使用世界坐标。浏览器通过以下公式在屏幕坐标和世界坐标之间转换。

~~~text
screenX = worldX * viewport.k + viewport.x
screenY = worldY * viewport.k + viewport.y
worldX  = (screenX - viewport.x) / viewport.k
worldY  = (screenY - viewport.y) / viewport.k
~~~

平移、缩放、双指缩放、小地图拖动和 Agent 镜头移动先更新 live viewport。浏览器用 requestAnimationFrame 更新合成层，空闲约 120 毫秒后再提交视图状态。高频 pointermove 不产生文档 operation。

### 6.8 节点、连线和插件节点合同

Canvas 文档的最小图模型如下。

~~~text
CanvasNode
  id
  type
  title
  position { x, y }
  width
  height
  parent_id
  stack_order
  schema_version
  metadata_json
  created_at
  updated_at

CanvasConnection
  id
  from_node_id
  to_node_id
  from_handle_id
  to_handle_id
  relation
  order
  metadata_json
~~~

节点类型首期至少覆盖 text、image、video、audio、drawing、script、config、frame、panorama、color_grade、media_conversion 和 batch_table。领域适配器可以注册 storyboard、character、scene 和 final 等语义类型，但平台仍按节点和连线的通用图模型保存。

Node Registry 是节点扩展的唯一入口。每个节点定义至少包含：

~~~text
type
owner
label
default_size
min_size
renderer
schema
resource_kind
generation_mode
accepted_input_kinds
max_input_count
show_output_connection
~~~

插件节点通过 manifest 注册，服务端校验 owner、type、schema 和 capability。插件被停用或卸载后，已有节点数据仍保留，前端显示安全占位和恢复提示，不能因为当前 renderer 不可用而删除文档内容。

连接校验至少包括：

- 两个端点必须存在。
- from_handle_id 和 to_handle_id 必须属于对应节点的输入输出能力。
- relation 必须属于节点类型允许的关系。
- max_input_count 和输入媒体类型必须满足 Node Registry。
- 删除 frame 或节点时显式处理子节点和关联连接。
- frame 折叠只改变渲染可见性，不删除子节点。

### 6.9 无限画布交互合同

基础编辑器需要覆盖以下交互，并让它们使用同一 CommandBus。

- 鼠标拖动画布、Space 加拖动、触控板平移和双指缩放。
- 鼠标滚轮缩放，缩放中心保持鼠标所在世界坐标。
- 单选、多选、框选、反选和选区范围操作。
- 节点拖动、批量移动、尺寸调整、保持比例和对齐辅助线。
- 从输出端点创建连接，拖动中展示连接草稿和非法目标反馈。
- frame 创建、移动、折叠、展开和子节点归属。
- 双击空白区域创建节点，右键菜单创建和批量操作。
- copy、paste、duplicate、delete、keyboard shortcut 和 undo/redo。
- fit-to-content、fit-selection、actual-size、小地图定位和搜索定位。
- focus mode、浮动 Dock、导入、分享和只读访问。

这些交互分为两类。

| 交互 | 客户端实时状态 | 服务端事实写入 |
|---|---|---|
| 平移、缩放、拖动预览 | live viewport、drag preview | 结束后提交最终位置或个人视图 |
| 节点创建、字段修改、删除 | CommandBus 和本地 history | Canvas Operation |
| 框选、悬停、工具栏 | selection、hover | 默认不写文档 |
| Presence 光标和拖拽影子 | WebSocket | 不写文档 |
| Agent 镜头跟随 | viewport transition、node pulse | 不修改用户视图事实 |

拖动结束时节点、连线、选区框和对齐线要使用同一份 drag offset 在同一帧更新。视口变化不能影响节点数组、资源绑定和持久化状态。

### 6.10 无限画布性能和媒体渲染

#### 空间查询

客户端维护节点和连线空间索引，根据 viewport 的世界坐标范围查询当前视口、进入缓冲区和保留缓冲区。空间查询只影响渲染候选集，不能删除或裁剪文档数据。

~~~text
view      当前可见区域
enter     view 外的预加载区域
retain    已挂载内容的保留区域
~~~

#### 三层 LOD

| LOD | 使用场景 | 内容 |
|---|---|---|
| shell | 远景或屏外区域 | 类型色块、尺寸、标题和连接入口 |
| preview | 进入缓冲区或远景媒体 | poster、缩略图和最少状态 |
| full | 屏内、选中、拖动、编辑和连接操作 | 完整节点组件和交互控件 |

LOD 使用进入和退出迟滞，避免缩放边界反复挂载和卸载。选中、拖动、连接、编辑和任务详情节点具有强制升级资格。屏内节点不能因为屏外预算耗尽而消失。

渲染层采用分工组合。

- DOM 负责完整节点和可访问编辑控件。
- Canvas 或 Leafer 图形层负责连接、框选、对齐线和拖动草稿。
- 空间索引和 render budget 决定候选节点和连接数量。
- 渐进挂载队列按帧预算升级完整节点。
- 交互期间暂停后台升级和低优先级动画。

首期预算只作为可调参数，不能作为容量承诺。运行时应观测手势帧 P50、P95、最大帧间隔、长任务、屏内节点、挂载节点和连接数量，再按设备档位调整。

#### 媒体访问

媒体节点采用 poster-first 状态机。

~~~text
no_poster
  -> requesting_poster
  -> poster_visible
  -> activating
  -> first_frame_ready
  -> player_visible
~~~

未选中的视频默认只渲染 poster，不挂载播放器。播放器真实出帧前保持 poster，签名过期、CORS 失败、断网和播放失败回退到 poster。普通展示不自动下载完整 Blob，Blob 只用于裁剪、导出、识别和明确的浏览器字节处理。

Canvas JSON 只保存 Resource、Asset、storage key、poster 引用和媒体元数据。临时签名 URL、blob URL、播放器实例和缓存 lease 只能存在于运行时。

### 6.11 本地恢复、同步和实时协作

浏览器恢复机制需要单独保存以下 journal 信息。

~~~text
canvas_local_journal
  document_id
  account_scope
  device_id
  base_revision
  submitted_mutation_id
  original_request_json
  local_projection_json
  tombstones_json
  storage_revision
  created_at
~~~

确认条件必须同时满足：

1. 服务端返回成功 receipt。
2. 客户端完成当前文档回读或等价的 revision 校准。
3. 本地投影和 journal 成功落盘。

在三项完成前不能删除 journal。网络超时、响应丢失和刷新都使用原 mutationId、原 baseRevision 和原 operations 重放。修改原请求内容后不能复用 mutationId。

本地 rebase 按实体处理。

- 节点、连线、顶层字段、Chat Session 和消息分别合并。
- 节点字段修改使用 before/expected。
- 文本字段可以做三方合并。
- 云端删除的节点不被迟到操作复活。
- 本地新建节点使用稳定 ID，重复创建通过 receipt 或内容摘要收敛。
- 账号切换会清理旧 scope 的 in-flight 请求、Blob、播放器和缓存。

实时协作分为两层。

| 层 | 传输 | 作用 |
|---|---|---|
| 事实写入 | HTTP operations | revision、receipt、审计和回放 |
| 实时提示 | WebSocket、Redis Pub/Sub | invalidate、Presence、Agent 活动和拖拽预览 |

Presence 至少包含 session_id、user_id、device_id、cursor、selected_node_ids、drag_preview、last_seen 和 TTL。连接断开后不释放服务端编辑租约，租约由 TTL 到期。WebSocket 断开时使用 HTTP sync status 校准，并允许轮询降级。

编辑 lease 只保护长时间文本、提示词和富文本输入，不锁整张画布。建议初始参数为 30 秒 TTL、5 秒续期、停止输入约 10 秒后停止续期、内容防抖约 1.2 秒，最终以真实输入法和双浏览器测试调整。

### 6.12 Agent 编辑和生成节点

Agent 对 Canvas 的写入分为四步。

~~~text
read snapshot
  -> preview impact
  -> approval and policy check
  -> apply operations
  -> verify postcondition
~~~

预览至少显示新增、修改、删除、连线变化、任务数量、预计额度和影响节点。应用后检查 beforeStateHash、afterStateHash、创建节点数、连接数、删除对象、任务状态和资源是否已经物化。

Agent 批量操作使用独立的 operation history。用户后续修改了同一节点或字段后，批次 undo 只能显示受影响对象和冲突原因，不能静默覆盖用户的新编辑。Agent 镜头跟随应合并短时间内的增量，避开输入框、Agent 面板和用户最近操作的视口，并通过节点轻闪提示变化。

生成节点使用版本化 GenerationSpec。

~~~text
GenerationSpec
  version
  mode
  prompt
  model_selection
  options
  reference_bindings
  text_input_mode
~~~

reference binding 需要保存 node_id 或 resource_id、media_type、role、order 和 latest 或 snapshot 解析策略。Provider 配置、密钥和最终路由不进入 Canvas 文档。

生成节点的 metadata 至少绑定：

~~~text
task_id
task_status
task_updated_at
resource_id
asset_version
generation_effect_key
~~~

run_generation 是一种明确的 Canvas Operation。Task 成功不代表节点已经完成资源物化，Task continuation 负责等待资源登记、回写节点和检查节点仍存在且任务绑定未变化。

Storyboard 和 batch table 作为复合节点保存：

- 输入快照和引用顺序。
- 行或镜头 ID。
- 并发限制。
- 每个条目的 Task、Attempt 和重试次数。
- 部分成功、失败和未知状态。
- 结果 Asset 和领域绑定。

## 6.13 对当前方案的补充判断

当前方案已经覆盖 Canvas document、snapshot、operation、binding、proposal、revision、receipt、SSE、Presence、local journal 和 edit lease。这些方向可以继续保留。

以下内容需要纳入首期技术细节：

1. CanvasNode、CanvasConnection、Frame、Handle 和 Node Registry 合同。
2. 文档事实、个人视图、Presence 和媒体运行时的状态分离。
3. world/screen 坐标变换、空间索引、LOD、渐进挂载和 render budget。
4. poster-first 媒体加载和展示访问与字节读取分离。
5. journal、tombstone、storage revision、实体级 rebase 和账号切换恢复。
6. HTTP operations 与 WebSocket Presence 的职责分层。
7. Agent operation preview、postcondition、批次 undo 和镜头跟随。
8. GenerationSpec、reference binding、batch/storyboard 和 Task continuation。

优先借鉴 open-ai-canvas 的 mutationId、CAS、receipt、编辑 lease、本地 journal、实体级 rebase、空间索引、LOD、Agent preview 和生成 continuation。服务端继续使用 SaaSForge 的 document、snapshot、operation、binding 分层，不直接复制整份 CanvasProject.PayloadJSON，也不把 viewport、selection 和 Presence 作为多人共享的文档事实。

## 7. 媒体任务绑定与共享生产运行时

### 7.0 GenerationSpec、MediaBinding 与 TaskContinuation

媒体节点不直接调用 Provider。它生成带版本和输入绑定的 GenerationSpec。

~~~text
GenerationSpec
  version
  mode
  prompt
  model_selection
  options
  reference_bindings
  text_input_mode

MediaBinding
  id
  document_id
  node_id
  generation_effect_key
  input_refs_json
  reference_order_json
  task_id
  task_status
  resource_id
  asset_version
  binding_revision
  status
~~~

reference binding 保存 node_id 或 resource_id、media_type、role、order、latest 或 snapshot 策略。Provider key、密钥和最终路由不进入 Canvas 文档。

run_generation 只创建 TaskCommand。它不能直接写入 Canvas output，也不能跳过额度预占、审批和领域校验。

TaskContinuation 按以下顺序物化结果。

~~~text
Provider result
  -> Attempt result
  -> Resource
  -> Asset version
  -> Domain binding
  -> Canvas projection
~~~

Continuation 必须重新检查 node_id、binding_revision、generation_effect_key、Task 状态和 credits 状态。相同幂等键不能重复创建正式 Asset。浏览器 pending output 只能进入内存或 local journal，只有 Asset 物化和 Canvas receipt 成功后才进入正式快照。

### 7.0.1 运行时故障语义

Provider 超时、网络中断或进程重启时进入 unknown 或 reconciling，不能直接当作失败并再次扣费。Task、Attempt、Billing、Resource、Canvas 和 Outbox 状态变更必须保持一致。Canvas projection 失败时保留可重试的 continuation 记录。

### 7.1 Task、Step 和 Attempt

Task 表示用户或 Agent 请求的生产目标。Step 表示可观测的执行步骤。Attempt 表示一次实际 Worker 执行和 Provider 调用。

~~~text
tasks
  id
  workspace_id
  domain_key
  task_type
  subject_type
  subject_id
  plan_id
  parent_task_id
  status
  priority
  input_json
  output_json
  cancel_requested_at
  created_at
  updated_at

task_steps
  id
  task_id
  step_key
  executor_key
  status
  depends_on_json
  input_json
  output_json
  sequence

task_attempts
  id
  task_id
  step_id
  attempt_no
  worker_id
  provider_key
  lease_expires_at
  status
  idempotency_key
  provider_request_id
  error_class
  started_at
  finished_at

task_events
  id
  task_id
  sequence
  event_type
  payload_json
  created_at
~~~

Task 状态采用单向主流程，同时允许恢复和取消。

~~~text
draft -> queued -> running -> succeeded
                         -> failed
                         -> canceling -> canceled
queued -> canceling -> canceled
failed -> retryable -> queued
unknown -> reconciling -> succeeded | failed | unknown
~~~

unknown 是必须持久化的状态。进程超时、网络断开或 Provider 未返回最终状态时，不能直接当作失败并再次扣费。

### 7.2 Worker 执行流程

~~~mermaid
sequenceDiagram
  participant API as Command Gateway
  participant DB as PostgreSQL
  participant O as Outbox
  participant R as River
  participant W as Worker
  participant P as Provider
  participant B as Billing
  participant E as Event Store

  API->>DB: 创建 Task、Step、credits hold
  DB->>O: 写入 task.queued
  O->>R: 投递 job
  R->>W: 获取租约
  W->>DB: 创建 Attempt
  W->>P: 调用 Provider
  P-->>W: 结果或异步 request id
  W->>DB: 写入资源引用和 Attempt 状态
  W->>B: 结算、释放或退款
  W->>E: 写入 TaskEvent 和诊断
  E-->>API: SSE 推送
~~~

### 7.3 AI 能力、供应商和 Provider Adapter

这三个概念处于不同层次。AI 能力描述产品可以做什么，AI 供应商描述由谁提供这项能力，Provider Adapter 描述系统如何调用该供应商。它们通过 capability key 和 provider key 关联，不能互相替代。

| 概念 | 主责 | 示例 | 存放和变化方式 |
| --- | --- | --- | --- |
| AI 能力 Capability | 产品能力目录、输入输出语义、媒体类型、能力版本、计量和价格映射 | text-generation、image-generation、video-generation | ai/catalog，可由后台配置和版本化 |
| AI 供应商 Provider | 外部服务身份、启用状态、账号、区域、可用模型和路由 | OpenRouter、Replicate、fal.ai、Bailian | 供应商目录和路由配置，运行时按快照使用 |
| Provider Adapter | 外部 API 协议、认证、提交、查询、取消、回调验签、结果和用量归一化、错误分类 | provider.OpenRouterHTTP、provider.ReplicateHTTP | Go 代码和运行时注册表，随部署发布 |
| AI execution | Task/Run/Attempt 生命周期、额度预占和结算、队列、重试、恢复和事件 | execution/usecase.Service | 共享生产运行时和领域端口 |

SaaSForge 已有统一的适配器边界，工作台直接复用 backend/internal/ai/provider.Adapter。统一工作台不在 task 包中重新定义同名适配器。

~~~go
type Adapter interface {
    Key() string
    Execute(context.Context, Input) (Output, error)
    Submit(context.Context, Input) (Output, error)
    Query(context.Context, string) (Output, error)
    Cancel(context.Context, string) error
    VerifyCallback(context.Context, Callback) (CallbackEvent, error)
    GetResult(context.Context, string) ([]byte, error)
    NormalizeUsage([]byte) (Usage, error)
    ClassifyError(error) ErrorClass
}
~~~

调用关系按以下顺序组织。

1. Agent、CreatePage 或 Canvas 提交一个能力请求，例如 video-generation，并携带输入引用、提示词和用户选择的偏好。
2. AI catalog 校验能力版本，选择 tier、route、provider、model、account 和 region，并确定计量和价格。
3. AI execution 预占 credits，创建 Run 和 Attempt，写入队列并负责取消、重试、恢复和最终结算。
4. Worker 通过 provider key 从适配器注册表解析 Provider Adapter。适配器把规范化输入转换为供应商请求，再把供应商状态、结果、用量和错误转换回平台格式。
5. 运行时把媒体结果写入 Resource 和 Asset，领域用例再把资源关联到剧集、商品或活动。

Provider Adapter 只处理供应商协议、回调、轮询、限流和错误映射。能力定义、模型路由、价格、额度、账本、Task 状态和领域业务状态分别由 catalog、AI execution、Billing、Task 和领域服务维护。

backend/internal/ai/bailian.go 中的同名 ProviderAdapter 是 Bailian 专用生成链路的局部协议，不能作为统一工作台的公共适配器合同。需要接入统一运行时时，应通过 backend/internal/ai/provider.Adapter 注册到 Provider Registry。

### 7.4 取消、重试和恢复

- 取消先写入 cancel_requested_at，Worker 在每个边界检查取消信号。
- 可取消的 Provider 调用执行远程 cancel，不能取消的调用进入 cancel_requested 并等待最终状态。
- 重试使用 retry_policy、指数退避和最大尝试次数。
- 网络错误、429 和供应商暂时不可用属于可重试错误。
- 参数错误、权限错误、额度不足和领域校验错误直接失败。
- Worker 在租约过期后由 River 重新领取，Attempt 使用幂等键避免重复结算。
- Provider 返回未知状态时创建 reconciliation job，按 request id 查询最终结果。
- 所有状态迁移写入 TaskEvent，状态更新和 Outbox 事件在同一事务中完成。

### 7.5 Workflow Runtime 定义和执行契约

共享生产运行时需要把“工作流图”“业务阶段”和“供应商调用”分成三层。Workflow Definition 描述可复用的图和约束，Workflow Run 描述一次冻结后的运行，Task、TaskStep 和 Attempt 描述实际执行。

#### 7.5.1 核心对象

~~~text
workflow_definition_versions
  id
  definition_key
  version
  scope
  graph_json
  capability_refs_json
  provider_profile_refs_json
  schema_digest
  status
  created_by
  created_at

workflow_runs
  id
  workspace_id
  definition_version_id
  proposal_id
  canvas_id
  domain_key
  domain_run_id
  revision
  status
  idempotency_key
  input_snapshot_json
  created_at
  updated_at

workflow_steps
  id
  workflow_run_id
  node_ref
  kind
  capability_key
  provider_profile_version_id
  status
  input_binding_json
  output_binding_json
  policy_json
  idempotency_key
  created_at
  updated_at

workflow_step_dependencies
  workflow_run_id
  upstream_step_id
  downstream_step_id
  condition_json
~~~

Workflow Definition 发布后不可变。修改图、能力引用、Provider workflow profile 或输出合同时创建新版本。Workflow Run 创建时记录 definition version、proposal version、canvas revision、catalog snapshot 和 profile digest，后续重试和恢复使用这些冻结事实。

Workflow Step 表示一次运行中的业务节点。它保存 node ref、节点类型、能力 key、依赖、输入绑定、输出绑定、执行策略和幂等键。Step 状态与 Attempt 状态分别维护，Step 反映节点整体结果，Attempt 反映某一次供应商调用或恢复尝试。

#### 7.5.2 从 Canvas Proposal 到生产任务

~~~text
CanvasProposal
  -> 校验 schema、DAG、能力、权限和额度
  -> 冻结 catalog snapshot
  -> 冻结 ProviderWorkflowProfile
  -> 创建 WorkflowRun 和 WorkflowStep
  -> 生成 Task、TaskStep 和 credits hold
  -> 写入 Outbox
  -> River Worker 领取 ready step
  -> 调用 Provider Adapter
  -> 物化 Resource 和 Asset
  -> 推进下游 step 或等待人工审批
~~~

编译器执行以下校验。

1. 校验 node ref 唯一性、连线方向、自环和循环依赖。
2. 校验每个节点引用的 Capability、模型参数、输入输出 schema 和 Provider workflow profile 版本。
3. 校验 workspace 权限、技能权限、审批策略、并发额度和 credits 预估。
4. 将 Canvas node、Resource、Asset 和领域对象转换成不可变的 input binding。执行期间读取绑定快照，不从可变画布实时推断输入。
5. 为每个可执行节点生成 TaskStep。具备全部依赖的 Step 进入 ready，其他 Step 进入 blocked。
6. 为每个 TaskStep 写入唯一的 step idempotency key。编译失败时不创建可执行 Task，也不产生额度扣费。

V1 只支持有向无环图、依赖完成后推进、显式人工审批和有限的 fan-out/fan-in。循环、动态代码节点和任意条件脚本保留给后续版本，并通过新的 definition schema version 引入。

#### 7.5.3 状态和 Attempt 映射

Workflow Run 使用 draft、proposed、approved、queued、running、waiting_review、succeeded、failed、cancelled 和 unknown 状态。Workflow Step 使用 blocked、ready、running、review、succeeded、failed、cancelled、skipped、unknown 和 reconciling 状态。

每个供应商提交、状态查询、结果下载和资源物化阶段创建或更新 Attempt。Attempt 至少记录以下事实。

~~~text
attempt_number
provider_key
provider_request_id
provider_profile_version_id
provider_profile_digest
input_digest
billing_unit_id
worker_lease_id
retry_count
transport_status
provider_status
result_digest
started_at
completed_at
~~~

Provider 返回异步 request id 后，Attempt 进入 submitted 或 polling。网络超时、进程中断和供应商未知状态进入 unknown 或 reconciling。恢复任务根据 provider request id 查询最终状态，成功后继续物化，失败后按原 billing unit 结算或释放。

#### 7.5.4 输入输出绑定

输入绑定支持 literal、Resource、Asset、Canvas node snapshot、上游 Step output 和领域对象引用。绑定记录引用 ID、版本、字段路径和 digest。

输出处理遵循以下顺序。

~~~text
Provider result
  -> Attempt result
  -> Resource
  -> Asset version
  -> Domain binding
  -> Canvas projection
~~~

领域服务负责决定 Asset 是否可以进入剧集、商品或营销活动。Canvas 只显示节点状态、资源引用、错误信息和可继续操作，任务、账务和供应商状态仍以共享运行时事实为准。

#### 7.5.5 Provider Workflow Profile

外部 RunningHub、ComfyUI 或相似工作流以独立 Profile 保存，原始 workflow JSON 与 Task 运行记录分开维护。

~~~text
provider_workflow_profile_versions
  id
  provider_key
  profile_key
  version
  capability_key
  workflow_id
  workflow_kind
  schema_version
  workflow_digest
  field_mapping_digest
  provider_protocol_version
  schema_json
  field_mapping_json
  status
  created_at
~~~

Profile 发布后不可变。TaskStep 只引用 profile version。Provider Adapter 在执行时接收统一的 Input 和 profile snapshot，负责将字段映射编译为供应商请求，并归一化状态、结果、用量和错误。

#### 7.5.6 事件、取消和恢复

以下事件进入 Event Store，并通过 Outbox 投递。

~~~text
workflow.started
workflow.approved
workflow.cancel_requested
workflow.completed
workflow.failed
step.ready
step.started
step.review_requested
step.completed
step.failed
attempt.submitted
attempt.unknown
attempt.reconciled
asset.materialized
~~~

SSE 和 WebSocket 只负责向画布、任务中心和领域页面投影事件。断线后通过 sequence 和 replay 恢复，事件事实保存在 Event Store。

取消先推进 Workflow Run 和 Step 的 cancel_requested 语义，再由 Worker 判断是否需要远程取消 Provider。重试复用原 Step idempotency key，并生成新的 Attempt。恢复通过 Workflow Run revision、Step idempotency key、Provider request id 和 Outbox 保障幂等，避免重复创建 Task、Asset 或扣费。

## 8. Resource、Asset 和 Billing

### 8.1 Resource 和 Asset

Resource 表示可引用的逻辑资源。Asset 表示某个 Resource 的具体版本、文件或派生结果。

~~~text
resources
  id
  workspace_id
  resource_type
  domain_key
  subject_type
  subject_id
  title
  status
  metadata_json
  created_by
  created_at
  updated_at

assets
  id
  resource_id
  version
  kind
  storage_key
  mime_type
  byte_size
  checksum
  source_task_id
  provider_key
  status
  created_at
~~~

Resource 具有稳定 ID，Asset 通过版本追加写入。删除采用状态标记和异步清理。R2 对象 key 不直接暴露给浏览器，下载使用短期签名 URL。

### 8.2 Billing 和额度

每个可能产生外部成本的 Task 在执行前创建 credits hold。

~~~text
credit_holds
  id
  workspace_id
  task_id
  estimate
  status
  idempotency_key
  created_at

credit_ledger
  id
  workspace_id
  entry_type
  amount
  reference_type
  reference_id
  idempotency_key
  created_at
~~~

额度流程使用 hold -> settle、hold -> release 或 hold -> partial_settle_and_release。账本只追加写入，结算、释放和退款回收使用唯一幂等键。

Agent 计划阶段只生成成本估计。真正扣费发生在 Task 被接受并创建 Attempt 前。审批页面显示预计额度、最大额度和可能产生的外部副作用。

### 8.3 Resource、Asset 和 Canvas 的关系

Canvas 节点只保存 resource_id、asset_id、task_id 或 domain_ref。媒体文件、商品正式字段和剧本正式字段不复制到 Canvas 作为唯一数据源。Projection 在读取时把领域状态和资源状态组合成可渲染节点。

## 9. 事件、诊断和审计

### 9.1 事务事件

平台模块在修改业务事实的同一事务中写入 Outbox。Outbox 记录包含：

~~~text
outbox_events
  id
  aggregate_type
  aggregate_id
  event_type
  event_version
  payload_json
  dedupe_key
  published_at
  created_at
~~~

发布器把 Outbox 投递给 River、SSE 和异步订阅者。订阅者需要使用自己的消费幂等键。跨模块事件只表达事实，不承载另一个模块的写入命令。

### 9.2 诊断模型

TaskEvent、AgentEvent 和 CanvasEvent 使用统一事件信封。

~~~json
{
  "eventId": "evt_01J...",
  "eventType": "task.attempt.failed",
  "aggregateType": "task",
  "aggregateId": "task_01J...",
  "workspaceId": "ws_01J...",
  "sequence": 17,
  "traceId": "trace_01J...",
  "causationId": "evt_01J...",
  "actor": {"type": "worker", "id": "worker-3"},
  "payload": {},
  "createdAt": "2026-11-28T10:00:00Z"
}
~~~

诊断信息分为用户可见和内部信息。用户可见信息说明当前状态、下一步和可恢复动作。内部信息保留 Provider request id、trace id、错误分类、退避时间和敏感字段脱敏结果。

### 9.3 审计

审计记录覆盖权限决策、审批、额度、Task 状态、Canvas 操作、资源访问和领域状态迁移。审计记录追加写入，包含 actor、workspace、source、before_digest、after_digest、reason 和 request metadata。

审计日志不能由 Agent 或浏览器直接写入。所有记录由服务端在领域事务或副作用边界创建。

## 10. 领域工作台接入

### 10.1 领域能力清单

每个领域发布版本化 manifest。

~~~json
{
  "domainKey": "drama",
  "displayName": "短剧工作台",
  "taskTypes": [
    "drama.script.generate",
    "drama.storyboard.generate",
    "drama.video.render"
  ],
  "canvasTypes": ["drama.project", "drama.episode", "drama.storyboard"],
  "resourceTypes": ["script", "character", "shot", "video"],
  "tools": ["drama.read_project", "drama.propose_scene_update"],
  "approvalPolicies": ["publish", "bulk_generate"]
}
~~~

平台在启动时加载 manifest，校验 task type、canvas type、tool 和权限策略的唯一性。领域发布新版本时保留旧版本的读取和迁移能力。

### 10.2 短剧工作台

短剧领域的正式模型包括 Project、Episode、Scene、Character、Shot、Review 和 Delivery。Canvas 负责剧本、分镜、时间线、素材卡和审片结果的组合呈现。

首批 TaskTemplate 包括：

- 生成剧本大纲
- 将剧本拆分为场次和镜头
- 生成角色设定和参考图
- 批量生成镜头素材
- 合成预览视频
- 审片意见回写

Agent 可以提出批量生成和状态更新计划。涉及发布、批量生成或高额额度时必须审批。

### 10.3 电商工作台

电商领域的正式模型包括 Product、SKU、ProductMedia、Campaign、Listing、Channel 和 Publication。Canvas 负责商品资料、素材变体、详情页、活动排期和渠道预览。

首批 TaskTemplate 包括：

- 从商品资料生成标题、卖点和详情页草稿
- 生成主图、场景图和短视频
- 生成渠道尺寸变体
- 检查素材和文案合规项
- 生成活动组合
- 提交渠道发布

渠道发布属于外部副作用。Agent 只能生成 proposal，经过审批后由 Task Runtime 执行并记录发布回执。

### 10.4 门店营销工作台

门店营销领域复用 Product、Asset、Campaign、Task、Canvas 和 Billing。领域服务额外维护 Store、Region、Offer、Placement 和 ChannelSchedule。门店营销先作为第三个领域适配器接入，不为平台增加专用基础表。

### 10.5 领域接入检查

新增领域必须提供：

1. Domain manifest 和版本迁移器。
2. TaskTemplate、DomainExecutor 和 Provider capability 映射。
3. CanvasDomainAdapter 和至少一个投影。
4. Resource、Asset 和正式业务实体的引用规则。
5. 权限、审批、计费和审计策略。
6. 领域用例测试和端到端验收场景。

## 11. API 契约

### 11.1 Agent API

~~~text
POST /v1/workspaces/{workspaceID}/agent/sessions
GET  /v1/agent/sessions/{sessionID}
POST /v1/agent/sessions/{sessionID}/messages
GET  /v1/agent/sessions/{sessionID}/events
GET  /v1/agent/plans/{planID}
POST /v1/agent/plans/{planID}/approve
POST /v1/agent/plans/{planID}/reject
POST /v1/agent/approvals/{approvalID}/approve
POST /v1/agent/approvals/{approvalID}/reject
~~~

message API 返回 turn、plan、approval 和创建的 Task 引用。长轮次通过 SSE 读取事件，客户端断线后使用 Last-Event-ID 续接。

### 11.2 Task API

~~~text
POST /v1/workspaces/{workspaceID}/tasks
GET  /v1/tasks/{taskID}
POST /v1/tasks/{taskID}/cancel
POST /v1/tasks/{taskID}/retry
GET  /v1/tasks/{taskID}/events
GET  /v1/tasks/{taskID}/diagnostics
~~~

创建 Task 必须携带 task_type、domain_key、input、resource_refs 和 idempotency key。重试接口创建新的 Task 或 Attempt，保留 parent_task_id 和失败原因。

### 11.3 Resource 和 Asset API

~~~text
POST /v1/workspaces/{workspaceID}/resources
GET  /v1/workspaces/{workspaceID}/resources
GET  /v1/resources/{resourceID}
POST /v1/resources/{resourceID}/assets
GET  /v1/assets/{assetID}/download-url
POST /v1/assets/{assetID}/archive
~~~

### 11.4 Canvas API

Canvas API 在第 6.5 节定义。所有 mutation 请求必须携带 mutationId 和 baseRevision。更新成功后返回 receipt 和 newRevision。客户端发送 If-Match 时，服务端把它映射到 baseRevision 检查。

### 11.5 跨 API 协议

- 所有写接口支持 Idempotency-Key。
- 所有读取和事件流都检查 workspace membership。
- User API 和 Admin API 使用不同的会话与路由装配。
- CSRF、来源校验和速率限制在 protocol 层完成。
- 业务规则位于 usecase 和领域服务。
- API 错误统一返回 code、message、details、request_id 和 retryable。

## 12. 安全设计

### 12.1 Workspace 和权限

权限计算至少包含 actor、workspace、role、domain_key、resource scope 和 action。服务端在每次工具调用、Task 创建、Asset 下载和 Canvas mutation 时重新校验，不使用模型传入的 role 或 scope 作为事实。

### 12.2 Session 和运行目录

- Agent session 只绑定一个 workspace 和 actor。
- Agent Runtime 使用每轮独立目录和一次性 bridge token。
- Token 只允许当前 run 的工具调用，设置过期时间和单次使用标记。
- 运行目录清理由 Worker 或 TTL job 完成。
- 模型上下文不携带长期凭证。
- Provider secret 由服务端 secret store 读取，不能进入 Agent prompt、Canvas 或事件 payload。

### 12.3 输入和外部访问

Tool Registry 对 JSON Schema、权限、资源 scope、额度和审批统一执行。需要访问 URL 的工具必须经过 SSRF 防护、域名白名单和超时控制。文件解析限制 MIME、大小、解压深度和恶意内容扫描。

### 12.4 管理员操作

Admin API 只提供 Provider、价格、Skill、Task、审计和 feature flag 管理。管理员不能绕过领域用例直接修改用户 Canvas 或额度账本。紧急修复通过带理由的受控命令完成并进入审计。

## 13. 从 Toonflow 和 open-ai-canvas 吸收的机制

open-ai-canvas 是面向短剧生产的实际产品，优点集中在 Agent 运行和 Canvas 协作机制。Toonflow 提供了另一套已验证的节点化生产、结构化 Canvas Tools、Agent 画布桥接、插件节点和媒体任务闭环。SaaSForge 应吸收这些机制，再按平台稳定边界重建契约。

### 13.0 Toonflow 作为节点化生产参考

Toonflow 的画布定位是短剧、漫剧和视频生产工作台。它把脚本、角色、场景、分镜、资产、3D 预演和媒体生成放进同一张可执行画布，并允许 Agent 通过结构化 Canvas Tools 查询和修改当前画布。

本方案吸收 Toonflow 的产品闭环和交互机制，保留 SaaSForge 的平台事实模型和治理边界。Toonflow 的工作区 JSON、浏览器 SSE 控制连接和进程内 pending call 只作为兼容导入、导出和本地体验适配器，不能成为统一工作台的 canonical state。

| Toonflow 机制 | 统一工作台落点 | 采纳方式 |
|---|---|---|
| 无限画布和节点、边、Frame | CanvasNode、CanvasConnection、Frame 和领域 renderer | 复用交互语义，服务端保存 revision 和 operation |
| getCanvas、findCanvasNodes、getNodeTools | CanvasToolManifest 和 Read/NodeTool | 复用查询前置、投影、分页和预算限制 |
| addNode、connectNodes、arrangeCanvas | CanvasOperation 和 CanvasCommandGateway | 复用操作拆分，增加 CAS、receipt、audit 和 replay |
| Agent canvasCall 浏览器桥接 | AgentCanvasBridge | 保留 Vue Flow 实时 UI，服务端负责提案、审批和事实写入 |
| Node Registry 和动态 nodeTools | Node Registry、Plugin Manifest 和 Tool Registry | 增加版本、digest、domain scope 和 side-effect policy |
| media task 与 nodeId、canvasPath 绑定 | GenerationSpec、MediaBinding 和 TaskContinuation | 映射到 Task、Step、Attempt、Resource、Asset 和 credits |
| 本地画布 JSON | Toonflow JSON importer/exporter | 仅作为迁移格式和离线兼容格式 |
| 文件 revision、原子写入和路径锁 | Canvas revision、mutation CAS、本地 journal 和 edit lease | 复用安全思想，平台事实迁移到 PostgreSQL |

Toonflow 的 Agent 交互控制层还提供 expectedRunId、abort、steer、follow-up、resend branch、goal、subAgent 和 automation 等机制。这些能力可以映射到 Agent Turn、Goal、Child Session 和 Event Journal，但不能把交互控制层的 plan/goal 直接当作生产 WorkflowRun 或审批计划。

Toonflow 的事件流主要依赖 NDJSON 输出、JSONL 会话和进程内控制连接。统一工作台需要增加持久化 event envelope、sequence、Last-Event-ID replay、checkpoint、跨进程 lease 和幂等 receipt，支持断线恢复、横向扩展、任务重试和账务一致性。

Toonflow 当前画布自动保存以文件快照为主。统一工作台采用 document、snapshot、operation、binding、proposal 和 event 六层模型，把 Vue Flow 作为 projection 和交互层。

Toonflow 插件可以动态加载节点组件和 nodeTools。统一工作台沿用节点 manifest、端口和工具发现机制，同时由服务端重新计算 actor、workspace、domain、resource、side-effect、approval 和 idempotency scope。插件停用只影响 renderer 和工具可用性，不删除已有节点事实。

Toonflow 的媒体任务记录 checkpoint、providerData、assets、files、owner、nodeId 和 canvasPath。统一工作台把这些信息拆分到 Task、Step、Attempt、ProviderWorkflowProfile、Resource、Asset 和 MediaBinding，并通过 TaskContinuation 回写 Canvas。

来源材料包括 [Toonflow README](https://github.com/HBAI-Ltd/Toonflow-app)、[Canvas Runtime](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/tools/canvas/src/runtime.ts)、[Canvas Tool Definitions](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/tools/canvas/src/index.ts)、[Agent Route](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/apps/server/src/routes/agent.ts)、[Canvas Control](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/apps/server/src/utils/mcp/control.ts)、[Node Scaffold](https://github.com/HBAI-Ltd/Toonflow-app/blob/master/packages/nodeScaffold/readme.md) 和 [Media Tasks](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/apps/server/src/utils/media/tasks.ts)。

### 13.1 直接吸收

| open-ai-canvas 机制 | SaaSForge 目标实现 | 采用理由 |
|---|---|---|
| Go Bridge 加 Node Agent Runtime | Agent Runtime 和 Tool Gateway | 把模型循环与权限、计费和业务写入隔开 |
| 一次性 token 和独立运行目录 | Agent run isolation | 避免跨轮次污染和凭证泄漏 |
| Tool Registry、JSON Schema、策略和审批 | typed tool manifest | 把模型输出约束在服务端可执行范围 |
| Event journal、sequence、SSE replay | 统一事件信封和事件流 | 支持断线续接、诊断和回放 |
| checkpoint 和 compaction | Agent Turn 恢复 | 控制上下文长度并支持长任务 |
| mutationId、baseRevision、before、expected、receipt | Canvas Operation Protocol | 防止覆盖编辑和重复写入 |
| edit lease、local journal、Presence | Canvas 协作层 | 支持长编辑、断网恢复和多人提示 |

### 13.2 需要重构的部分

| 现有机制 | 主要问题 | SaaSForge 处理 |
|---|---|---|
| CloudAgentExecution | 运行记录与业务平台边界混合 | 拆为 agent_sessions、agent_turns、agent_runs 和 agent_events |
| CloudAgentCanvasMutation | 绑定单一 Agent 业务流程 | 提升为通用 canvas_proposals 和 canvas_operations |
| CanvasProject.PayloadJSON | 整个文档作为 JSON 载荷，字段演进和并发成本高 | 使用 document、snapshot、operation、binding 四层模型 |
| 旧 Task 模型 | Task、供应商、媒体、计费和领域状态耦合 | 拆为 task、step、attempt、resource、asset 和领域实体 |
| GORM SQLite/Postgres 双模式 | 生产行为和开发行为容易漂移 | SaaSForge 统一 PostgreSQL 和版本化 migration |
| 事件与 Presence | 实时状态和持久化事实边界容易混淆 | Event Store 负责事实，Redis/WS 只负责临时 Presence |

### 13.3 迁移映射

~~~text
CloudAgentExecution
  -> agent_sessions
  -> agent_turns
  -> agent_runs
  -> agent_events
  -> agent_checkpoints

CloudAgentCanvasMutation
  -> canvas_proposals
  -> canvas_operations
  -> canvas_events

CanvasProject.PayloadJSON
  -> canvas_documents
  -> canvas_snapshots
  -> canvas_bindings
  -> domain projections

旧 Task、Media、UserAsset
  -> tasks / task_steps / task_attempts
  -> resources / assets
  -> drama、commerce、storemarketing 正式实体
~~~

### 13.4 与 open-ai-canvas 的优缺点对比

分析对象是本机目录 /Users/ll/work/open-ai-canvas。该项目已经是面向短剧生产的完整产品，包含前端 Canvas、Go API、Redis、任务处理、Agent Runtime 和领域页面。它适合验证短剧生产闭环，SaaSForge 适合承载多领域和多工作区的平台化边界。

| 维度 | open-ai-canvas 的优势 | open-ai-canvas 的局限 | 本方案的取舍 |
|---|---|---|---|
| Agent | 已有独立 Node Runtime、Go Bridge、工具策略、审批、记忆、checkpoint 和事件流 | Agent、云执行和短剧业务模型耦合较深 | 保留运行机制，拆出 Agent session、Task 和领域服务 |
| Canvas | 已有 mutation、revision、receipt、冲突检测、edit lease、本地 journal 和实时协作 | CanvasProject 的大 JSON 文档和历史兼容字段会增加演进成本 | 采用 document、snapshot、operation、binding 四层模型 |
| 任务 | 已能覆盖媒体生成和异步执行 | Task 同时承担领域状态、供应商、媒体和计费职责，复用边界不清 | 用 Task、Step、Attempt、ProviderAdapter 和 DomainExecutor 分层 |
| 供应商 | 真实供应商接入和媒体生产经验较完整 | 供应商协议和产品流程容易向上泄漏 | 把供应商限制在 ProviderAdapter，统一 Resource 和 Asset 输出 |
| 领域覆盖 | 短剧领域深度高，可直接验证镜头、剧集和审片流程 | 电商或其他领域接入需要复制现有业务结构 | 通过 manifest、TaskTemplate 和 CanvasDomainAdapter 接入领域 |
| 数据库 | SQLite 开发体验好，PostgreSQL 也有运行支持 | 双数据库行为可能产生迁移、锁和 JSON 差异 | SaaSForge 统一 PostgreSQL、版本化 migration 和临时数据库验收 |
| 平台治理 | 具备用户、任务、媒体和 Agent 的实际流程经验 | 通用 SaaS 的 workspace、credits、Admin 策略和跨领域契约需要重新抽象 | 以 SaaSForge 现有 identity、credits、AI catalog、filevault 为平台底座 |
| 产品交付 | 能快速形成一个垂直领域产品 | 全局 app 层容易继续膨胀，边界调整成本较高 | 遵守 feature vertical、usecase 和 ports 的依赖方向 |

最终选择是机制复用和契约重建。直接复制 open-ai-canvas 的业务表和页面会保留短剧耦合，完全重新实现则会丢失已经验证的 Agent 和 Canvas 可靠性机制。

### 13.5 工作流能力的专项对比

open-ai-canvas 中存在三种工作流。它们使用相同名称，但事实主责和运行方式不同，接入统一工作台时需要分别映射。

| open-ai-canvas 机制 | 主要实现 | 实际语义 | 统一工作台映射 |
|---|---|---|---|
| 画布 Agent 工作流 | CanvasWorkflowInput、workflow builder、CanvasOperation、creative proposal | Agent 生成一组节点、引用和连线，经过预览与审批后写入画布，并按依赖准备媒体生成 | Agent Plan/Proposal 加 CanvasOperation。它描述用户可见的计划和文档变更 |
| 外部 Provider 工作流 | RunningHub Workflow/App、workflowJson、字段映射、测试工作台、提交和轮询 | 把外部 ComfyUI 类图作为一次图片、视频或音频生成调用 | Provider workflow profile 加 ProviderAdapter。运行时编译成规范化 Input |
| 短剧领域工作流 | 模板版本、实例、步骤、状态门禁、产物登记 | 剧情、资产、分镜、预演、视频和交付的业务阶段 | DomainWorkflow 加 DomainExecutor。它维护领域阶段和业务完成条件 |

画布 Agent 工作流的核心入口是 CanvasWorkflowInput。它包含节点 ref、节点类型、素材引用、连线、布局方向和 autoRun，builder 会生成 add_node、connect_nodes、select_nodes 和 run_generation 操作。creative proposal 会校验引用循环、模型能力、视频规格和方案版本，再等待用户确认。run_generation 表达执行意图，真实媒体生产仍通过生成任务完成。它适合作为 Agent 的可审阅计划，不能单独承担共享运行时的租约、重试、unknown、reconciliation 和账务事实。

外部 Provider 工作流有完整的配置体验。用户可以拉取 workflow 或 App，读取拓扑 JSON，编辑动态字段映射，在测试工作台上传参考素材并运行真实请求。服务端会推断字段、校验媒体槽位、上传素材、组装供应商参数、提交请求、保存 provider request id、轮询状态并下载结果。这部分适合沉淀为 ProviderAdapter 的 workflow execution profile，profile 应保存 workflow digest、schema version、字段映射和供应商协议版本，Task 和 Attempt 只引用冻结后的 profile。

短剧领域工作流是业务状态机。open-ai-canvas 已有短剧模板 v2，包含 story、assets、storyboard、previz、video 和 delivery 步骤，并对分镜版本、待确认资产、动作预演和可交付视频设置完成门禁。它与画布节点图的区别在于，领域工作流决定业务是否进入下一阶段，画布只展示和编辑阶段所需的文档与素材。

| open-ai-canvas 概念 | 统一工作台落点 |
|---|---|
| CanvasWorkflowInput 和 proposal.workflow | AgentPlan、CanvasProposal、CanvasOperation |
| generationItems | TaskStep 的输入规格和依赖 |
| run_generation | TaskCommandGateway 的创建或恢复命令 |
| workflowJson 和 WorkflowFieldMapping | ProviderWorkflowProfile 的不可变版本和字段编译规则 |
| provider request id、轮询和下载 | Attempt 的 provider submission、poll、materialize 阶段 |
| WorkflowTemplateVersion 和 WorkflowInstance | DomainWorkflowDefinition、DomainWorkflowRun |
| WorkflowStepTask 和 ProductionTaskLink | TaskStep 与 Resource、Asset、领域实体的绑定 |

统一工作台应补齐四项工作流细节。

1. 共享运行时增加 workflow definition version、workflow run、step dependency 和 step input/output binding。工作流节点执行时生成 TaskStep，每次供应商调用生成 Attempt。
2. Provider workflow 作为目录和路由的配置快照，经过 digest 和 schema 校验后进入 Attempt。Provider Adapter 只负责协议转换和状态归一化。
3. DomainWorkflow 维护短剧、电商和门店营销的阶段、门禁和产物关系。领域阶段不直接复用 CanvasNodeType。
4. Canvas 维护可视化节点、人工编辑、proposal 和操作回执。任务状态、账务状态和供应商状态通过 TaskEvent、Resource 和 Asset 投影到画布。

这样可以同时保留 open-ai-canvas 的节点编排、审批和 Provider 字段映射能力，并将每个可执行节点纳入共享 Task、Step、Attempt、Billing、诊断和恢复协议。

### 13.6 技能能力的专项对比

`open-ai-canvas` 的技能库已经覆盖短剧影视、电商和创意内容的发现、安装、编辑、分类、推荐和 Agent 使用。它的技能包通常由 `SKILL.md` 总纲、按需读取的卡片文件、触发条件、交付结构、质量门槛和工位边界组成。比如剪辑节奏技能明确负责创作方法论，生产流程和模型参数交给其他市场技能。三幕式短剧工厂技能则把角色设定、分集、分镜和视频提示词串成多阶段方法，并通过细分技能按需加载。

这类 Skill 与 SaaSForge 现有 AI 能力和供应商是上下游关系。AI catalog 的 Provider、Capability 和 Price 回答“谁执行、能产出什么、怎样计价”，Provider Adapter 负责 Submit、Query、Cancel、回调和用量归一化，AI execution 负责 credits、队列、幂等和运行状态。Skill 只在 Planner 和 Context Builder 阶段提供方法、约束和输入组织方式，不能替代 Capability、Provider Adapter 或 AI execution，也不能直接访问供应商 SDK。

| 维度 | open-ai-canvas | SaaSForge 当前基线 | 结论 |
|---|---|---|---|
| 技能定位 | 内容优先的方法论包，Agent 通过搜索或点名读取正文 | 目录优先的可发布条目，绑定 workflow、capabilities、inputs、confirmations 和 production profile | SaaSForge 保留治理字段，同时补充内容包运行时 |
| 版本和复现 | 运行开始冻结技能版本，读取时检查仍已安装且版本未变 | 创意草稿保存精确 `skillVersionId`，生产任务也记录技能版本 | 已有版本锚点可复用，需扩展到 Agent 会话和 SkillContextSnapshot |
| 调用方式 | 支持 `@[skill:id]`、自然 `@技能名`、`/技能名`，并支持 `skill_search` 和 `skill_read_file` | 当前 Creative Workbench 通过选择器选一个精确技能版本 | 增加 Composer mention 解析和多技能选择，保留显式选择作为稳定入口 |
| 内容读取 | `SKILL.md` 加相关文本文件的渐进披露，设置文件数和字符预算 | 当前契约描述技能展示和生产配置，没有通用技能文件读取协议 | 增加包文件、文本白名单、上下文预算和文件哈希 |
| 自动发现 | 已安装技能有 `auto` 和 `manual` 模式，Agent 可按任务检索 | 当前技能选择主要由用户操作完成 | 先实现 manual，再受控开放 auto，所有自动发现都受工作区授权约束 |
| 分类和推荐 | 内置 drama、ecommerce、creative、social、others，另有行业推荐和场景预设 | 已有目录搜索、收藏、开放状态和工作台选择 | 复用现有 catalog 权限和发布状态，补充平台分类、行业推荐和预设 |
| 社区来源 | 支持 Markdown、ZIP 和 GitHub，保存 source ref、commit、同步状态和 content hash | 当前技能主路径是后台 catalog 草稿和发布 | 引入 GitHub 导入状态机、提交号固定、审核和版本替换 |
| 工具边界 | 技能包只提供参考资料，Agent 通过受控技能工具读取 | 设计基线已有 tool allowlist 和 approval policy | 继续由平台策略授权，技能正文不能授权工具 |
| 生产绑定 | 技能方法和生产工作流可能分别安装，再由 Agent 组合 | Skill 版本显式绑定注册 workflow 和能力、营销计划、制作规格 | 允许 Skill 引用 Workflow 和 Capability，但执行仍走统一 Task 和 Provider Adapter |
| 审核治理 | 社区包导入和管理员技能管理存在，用户级 GitHub 自助安装受权限限制 | 已有后台草稿、发布、停用、紧急停止、依赖校验和审计 | 用 SaaSForge 的发布治理包住社区导入，不把 GitHub 内容直接投入生产 |

当前系统存在一个需要修正的过渡性混淆。`user_surface_adapters.go` 中的 `publishedSkillForCapability` 会把每个 active Capability 包装成 `capability:<key>` 的合成 Skill。这可以支撑旧用户入口，但会让“能力是什么”和“方法怎么用”共享同一 ID 语义。后续应让 `SkillVersion`、`CapabilityVersion` 和 `WorkflowDefinitionVersion` 使用独立主键，再通过引用关系连接。历史兼容入口可以继续返回合成视图，但不能把它作为新的领域事实。

当前系统已经具备的部分包括目录后台、草稿和版本发布、发布前 readiness 校验、紧急停止、工作区发布技能查询、创意输入的精确技能版本选择、制作规格来源摘要和任务上的技能版本记录。当前仍缺少通用 Agent 技能运行时、对话 `@技能` 协议、技能包正文和文件清单的统一读取、会话级版本冻结、上下文来源记录以及 GitHub 社区包的产品化审核闭环。

推荐的落地顺序如下。

1. **P0 分离对象语义**。停止新增 capability-to-skill 合成事实，补齐独立的 `SkillDefinition`、`SkillVersion` 和 `SkillSource` 引用，并让已有 Creative Workbench 继续保存精确版本。
2. **P1 接入 Agent Runtime**。实现技能目录快照、`manual` 模式、`@[skill:id]` 和自然语言别名解析、技能版本冻结、`skill_search`、`skill_read_file` 以及上下文和文件哈希记录。
3. **P2 建立领域技能库**。导入短剧影视、电商营销和创意设计的内置包，按方法论、生产流程和质量检查拆包，使用行业分类和场景预设提供发现入口。
4. **P3 引入社区技能**。支持 GitHub 提交号固定、包结构校验、内容和许可证扫描、人工审核、同步失败和新版本替换。自助安装只在策略开放后启用。
5. **P4 绑定执行治理**。将技能声明的输入、输出、能力、工作流、工具和审批要求编译进 Agent Plan 和共享生产运行时，由服务端再次校验后创建 Task。
6. **P5 开放自动发现**。根据领域、任务和已安装技能推荐 `auto` 技能，保留用户确认、上下文预算、审计和可回放版本边界。

## 14. 数据迁移和落地顺序

### 14.0 Toonflow 能力接入顺序

Toonflow 能力按兼容层、事实层和运行时三步迁移，避免把本地画布 JSON 直接提升为平台主数据。

1. 实现 Toonflow JSON importer/exporter，校验 toonflowCanvas 标记、节点 ID、边引用、viewport 和资源路径。
2. 建立 Node Registry adapter，将 Toonflow node type、handles、outputs 和 nodeTools 映射为统一 NodeManifest。
3. 建立 Resource/Asset output adapter，将 assets/<nodeId>、outputs 和 media reference 映射为 Resource、Asset 和 CanvasBinding。
4. 让 Vue Flow 读取 canonical Canvas projection，保留本地导入和导出作为兼容入口。
5. 将 Agent canvasCall 从浏览器 SSE 直调切换到 CanvasCommandGateway，浏览器桥接只保留插件 UI、viewport 和本地媒体能力。
6. 将 mediaTasks 的 taskId、nodeId 和 canvasPath 作为迁移索引，写入 Task、Step、Attempt、MediaBinding 和 generation_effect_key。
7. 启用 CanvasOperation、CanvasProposal、CanvasEvent、SSE replay、local journal、edit lease 和 Presence。
8. 最后迁移短剧领域工作流和正式业务实体，完成后再关闭旧 JSON 直接写入入口。

每一步都保留旧数据和映射表。迁移期间只允许一个写入主路径，导入、回写和事件投影分别记录 source_revision、target_revision 和 content_digest。

### 14.1 P0 统一契约

先落地平台 ID、workspace scope、事件信封、错误模型、Idempotency-Key、Resource/Asset 引用和 Task 基础状态。此阶段不接真实 Agent。

验收重点是跨模块契约、权限边界、credits 账本幂等和 Outbox 投递。

### 14.2 P1 共享生产运行时

实现 Task、Step、Attempt、River Worker、ProviderAdapter、取消、重试、恢复、诊断和 billing hold。先使用 Simulator Provider 验证生命周期，再接入真实供应商。

### 14.3 P2 Canvas

实现单文档、block 节点、revision、operation log、snapshot、SSE、local journal、undo 和领域适配器。首个切片只允许短剧 storyboard 或电商商品资料二选一，避免同时引入复杂时间线。

### 14.4 P3 Agent

实现 Go Bridge、Node Runtime、Context Builder、PlannerModel、Tool Registry、ApprovalGateway、checkpoint 和事件回放。首个闭环是 Agent 生成 Plan，经审批创建 Task，再把 Task 状态和结果写回 Canvas。

### 14.5 P4 短剧工作台

迁移项目、剧本、场次、镜头、角色和素材引用。旧页面先通过领域适配器读取新模型，逐步把写入切换到新 usecase。保留旧 ID 映射和只读回退窗口。

### 14.6 P5 电商和门店营销

先接商品资料和素材变体，再接活动、渠道发布和门店排期。每个外部发布动作必须经过 approval、Task、Attempt 和回执闭环。

### 14.7 回滚和数据兼容

- 每个迁移步骤有独立 migration 和回滚说明。
- 新旧模型并行读取期间只允许一个写入主路径。
- 事件消费者支持旧事件版本和新事件版本。
- 迁移失败时保留原表和映射表，不删除历史事实。
- 完成切换后再清理兼容入口，并单独提交清理变更。

## 15. 测试和验收

### 15.1 Agent 验收

- 模型输出不符合 schema 时被拒绝并记录原因。
- 无权限的工具调用不能进入执行层。
- 高风险工具进入审批，不会被模型自动绕过。
- 同一个 turn 重试不会重复创建 Task 或扣费。
- 上下文只读取当前 workspace 和授权资源。
- checkpoint 恢复后不会重复执行已确认的 tool call。
- 事件流断线后能从 Last-Event-ID 继续。
- expectedSessionRevision 过期时拒绝旧 turn，并保留原事件分支。
- abort 后不能继续产生未批准的 Canvas 或媒体副作用。
- steer、follow-up 和 resend branch 按 turn 顺序写入事件。
- AgentCanvasBridge 断线后能根据 sequence 和 receipt 去重恢复。
- proposal 未经过 observe、check 和 approval 时不能应用正式 Canvas。
- proposal 对应的 Agent Turn 失败后，私有 draft 自动过期。

### 15.2 Canvas 验收

- 两个客户端基于同一 revision 更新时，一个成功，一个收到 conflict。
- 相同 mutationId 重试返回同一 receipt。
- before 或 expected 不匹配时不能覆盖当前值。
- undo 生成新操作并保留审计记录。
- 浏览器刷新或断网后 local journal 能恢复未确认操作。
- Agent proposal 能被人工审批、拒绝和部分应用。
- 领域适配器拒绝非法状态迁移。
- CanvasTool Read 查询支持 projection、cursor 和 64 KiB 响应预算。
- CanvasTool Mutate 会校验真实 handles、baseRevision、before 和 expected。
- 插件停用后已有节点显示安全占位，节点数据和边仍可导出。
- schema migration 产生新版本和迁移 receipt，不覆盖旧节点事实。
- Presence、viewport 和 drag preview 不会写入文档 operation。

### 15.3 Runtime 验收

- Worker 租约过期后能恢复执行。
- Provider 超时进入 unknown 和 reconciliation。
- cancel、retry、refund 和 settle 具有幂等性。
- Provider 回调重复到达不会重复创建 Asset 或扣费。
- Task、Attempt、Billing 和事件在失败场景下保持一致。
- generation_effect_key 重试不会重复创建正式 Asset。
- Task succeeded 但 Canvas projection 失败时，continuation 可以安全重试。
- media binding revision 变化后，旧任务结果不能覆盖新绑定。
- Provider workflow profile 版本冻结后，重试不会读取新版本配置。

### 15.4 端到端验收

每个领域至少具备一个隔离环境端到端场景。

~~~text
创建工作区
  -> 登录并创建领域项目
  -> Agent 读取上下文
  -> Agent 生成 Plan
  -> 用户审批
  -> 创建 Task 和额度 hold
  -> Worker 调用 Simulator Provider
  -> 生成 Resource 和 Asset
  -> Canvas 应用 proposal
  -> SSE 推送结果
  -> 用户撤销或重新生成
  -> 审计记录完整
~~~

验证环境使用临时 PostgreSQL、River、Redis、R2 兼容存储、模拟 Provider 和邮件或通知测试适配器。不要用真实生产凭证作为测试输入。

## 16. 主要风险和控制

| 风险 | 控制 |
|---|---|
| Agent 越权写入 | 服务端 Tool Registry、scope 重算和 ApprovalGateway |
| 任务重复执行 | Task/Attempt 幂等键、Provider request id 和账本唯一约束 |
| Provider 状态未知 | unknown、reconciliation 和人工诊断入口 |
| Canvas 覆盖编辑 | revision、before/expected、receipt 和 conflict UI |
| Canvas 文档膨胀 | snapshot、增量 operation 和 projection |
| 多领域重复建设 | Domain manifest、TaskTemplate、CanvasDomainAdapter 和通用 Resource |
| 实时事件丢失 | Outbox、sequence、SSE replay 和快照重读 |
| 迁移造成数据分叉 | 单写入主路径、映射表和兼容事件版本 |
| 外部副作用误发布 | approval、publish Task、回执和审计 |
| 模型上下文泄漏 | workspace scope、敏感字段分级、短期引用和脱敏 |

## 17. SaaSForge 原生插件系统与扩展治理

Agent、Canvas、Skill、AI catalog、ProviderAdapter、credits、filevault 和审批的执行边界已经在前文定义。本节把 Toonflow 的 Node、Tool、Skill、Provider 和 Extension 能力模型收敛为 SaaSForge 的插件治理层，维护插件来源、版本、安装、授权和审计。

插件系统需要完成以下目标：

- 将 Toonflow 的 Node、Tool、Skill、Provider 和 Extension 能力映射到 SaaSForge 的多租户架构。
- 为每个插件提供不可变版本、来源、digest、宿主兼容矩阵和审核状态。
- 支持平台目录、workspace 安装、启用、停用、撤销和配置保存。
- 让每次插件调用经过 actor、workspace、domain、resource、capability 和 approval 校验。
- 将插件产生的 AI 运行、文件输出、异步任务、credits 和事件接入已有平台事实源。
- 保留安装、调用、策略决策和撤销审计记录。

以下边界属于首期约束：

- 不兼容 Toonflow 的可执行 `.tool.js`、`.umd.js`、Provider `.ts` 或动态 import 机制。
- User API、Admin API 和 Worker 不运行用户上传的 JavaScript、TypeScript、Bun 或 Node 代码。
- 插件不能直接访问 PostgreSQL、R2 SDK、支付、身份、credits 账本或进程 shell。
- 不引入第二套 Agent Runtime、Canvas 存储、Skill 版本库或 Provider 执行器。
- 插件市场的描述、评分和作者文案不能作为权限声明。

### 17.1 插件类型和归属

| 类型 | 首期形态 | 运行方式 | 事实主责 |
| --- | --- | --- | --- |
| Skill | `SKILL.md` 与允许的文本资料 | Skill Runtime 渐进读取 | `ai/catalog` |
| Tool | JSON Schema、handler key 和配置 schema | Agent Tool Registry 调用已登记 handler | `agent` 与归属业务模块 |
| Canvas Node | 节点 schema、端口、配置和 renderer key | Canvas Gateway 校验，宿主 renderer 展示 | `canvas` 与归属领域 |
| Provider | Provider 声明、模型能力和 adapter key | 已部署的 Go ProviderAdapter | `ai/catalog`、`ai/execution` |
| Document Extension | 文件类型、renderer key 和配置 schema | 宿主文档面板或受限 iframe | `content`、`filevault` |

不同插件类型共享版本、来源、审核和安装治理，但不共享业务执行实现。Agent Tool 继续使用第 5.5 节的 Tool Registry，Canvas Node 继续使用第 6.8 节的 Node Registry，Skill 继续使用第 5.6.1 节的 Skill Runtime，Provider 继续使用第 7.3 节的 Provider Adapter。

Provider 清单只能引用部署中已登记的 `adapter_key`。管理员审核适配器版本、来源和兼容矩阵，用户不能通过插件上传 TypeScript 适配器。

### 17.2 插件包和 Manifest

插件包采用 `manifest.json` 与 `content/` 目录。安装器先读取和校验 Manifest，再保存 artifact。数据库保存 digest 和 filevault 引用，R2 保存不可变文件。

公共 Manifest 至少包含以下字段：

~~~json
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
~~~

类型专属字段按以下规则扩展：

- Skill 增加入口文件、资料文件、输入输出 schema、`tool_allowlist` 和 `context_budget`。
- Tool 增加 `handler`、side effect 等级、approval policy 和 domain scope。
- Canvas Node 增加 handles、accepted input kinds、output kinds、renderer key、migration key 和 tool refs。
- Provider 增加 `adapter_key`、模型能力、请求参数 schema、价格能力和恢复能力。
- Document Extension 增加文件后缀、MIME 类型、resource kind 和 renderer key。

Manifest 中的能力、工具白名单和审批字段只能表达申请意图。最终授权由服务端根据 actor、workspace、domain、资源和当前策略重新计算。

### 17.3 Registry、artifact 和 workspace 绑定

插件模块维护插件生命周期和治理，不写其他领域的主责表。核心数据模型如下：

~~~text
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
~~~

`plugin_versions` 发布后不可变。修订 Manifest、内容、handler key、能力列表或依赖必须生成新版本。workspace 绑定引用明确的 `plugin_version_id`，更新使用新版本绑定和迁移策略，不能让已有 Agent Session、Canvas Proposal 或 Task 自动漂移到最新版本。

Skill 版本继续由 `ai/catalog` 维护。插件系统只保存插件版本和 Skill 版本之间的来源关联，Agent Session 冻结最终的 `skill_version_id`。Skill 内容和附属资料通过 filevault 保存。

Provider 继续由 `ai/catalog` 和 `ai/execution` 维护。插件系统只保存 Provider 声明、适配器来源、审核状态和 `adapter_key` 关联，不复制模型、价格、余额或运行状态表。

### 17.4 能力与权限模型

权限采用 deny-by-default。插件安装完成后没有默认的文件、网络、Canvas 或 AI 权限。

首期可登记的能力键如下：

~~~text
workspace.file.read
workspace.file.write
ai.catalog.read
ai.run.create
media.output.read
canvas.read
canvas.propose
network.fetch
~~~

能力授权至少包含以下范围：

~~~text
workspace_id
plugin_version_id
actor_scope
resource_scope
path_prefix
domain_scope
network_allowlist
expires_at
approval_policy
~~~

以下能力不对插件开放：

~~~text
identity.read_sensitive
payment.create
payment.refund
credits.adjust
database.raw_query
process.shell
filesystem.outside_workspace
provider.raw_sdk
~~~

Tool 只能通过 Tool Registry 调用 handler。Canvas Node 只能通过 Canvas Gateway 提交 Proposal 或 TaskCommand。Skill 内容只能作为参考上下文，不能覆盖系统规则、权限策略、审批策略或用户明确要求。Document Extension 只能读取宿主传入的 NodeContext 或文档资源引用。

### 17.5 生命周期、冻结和撤销

~~~mermaid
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
~~~

安装和发布流程如下：

1. Admin 上传或登记插件包，并生成上传意图。
2. 服务端校验 Manifest、JSON Schema、版本、大小、digest、依赖、许可证和宿主兼容范围。
3. Skill 包检查允许的文件类型、路径、文件数量和总大小。首期禁止脚本执行文件。
4. 扫描完成后进入审核，记录来源、审核人和策略版本。
5. 发布生成不可变 `plugin_version`，写入 filevault 和 plugin registry。
6. workspace 管理员安装指定版本，选择配置和能力授权。
7. Agent Session、Canvas Proposal 或 Task 创建时冻结插件版本、配置和能力快照。
8. Gateway 在每次调用前重新计算权限，再交给 Tool、Canvas、Skill 或 AI execution。
9. 调用、任务、credits 和事件在同一业务链路中关联。

停用阻止新的调用并保留历史记录。撤销阻止新的安装和绑定。已有任务根据任务策略完成、取消或进入 `reconciliation_required`。卸载前需要处理仍在运行的任务和仍被 Canvas 引用的版本。

### 17.6 调用、事务和审计

插件调用使用以下记录关联策略：

~~~text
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
~~~

调用记录保存输入摘要和输出引用。原始密钥、完整模型请求、完整媒体内容和敏感文件正文不进入普通审计日志。

- 发布、撤销、workspace 安装和 capability grant 使用幂等键。
- `plugin_versions` 发布后禁止更新，修改必须创建新版本。
- 安装事件、绑定状态和审计事件在同一数据库事务中提交。
- 插件调用之前创建 `plugin_invocation`，调用结果通过同一 invocation 更新。
- AI 生产复用现有 credits reservation、settlement、release 和 reconciliation 语义。
- 需要外部 I/O 的操作在事务提交后通过 Outbox 和 River 执行。
- Worker 以 `plugin_version_id`、digest 和 invocation ID 恢复，不从当前市场记录重新解析版本。
- 版本撤销不会删除历史 artifact、调用记录或任务输入引用。

### 17.7 API、页面和运行时边界

User API 提供 workspace 级查询和安装操作：

~~~text
GET    /v1/workspaces/{workspaceID}/plugins
POST   /v1/workspaces/{workspaceID}/plugins/install
PATCH  /v1/workspaces/{workspaceID}/plugins/bindings/{bindingID}
GET    /v1/workspaces/{workspaceID}/plugins/{pluginID}/versions
~~~

Admin API 提供审核、发布、撤销和审计查询：

~~~text
GET    /v1/admin/plugins
POST   /v1/admin/plugins
POST   /v1/admin/plugins/{pluginID}/versions
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/review
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/publish
POST   /v1/admin/plugins/{pluginID}/versions/{versionID}/revoke
GET    /v1/admin/plugin-invocations
~~~

OpenAPI 源契约维护插件资源、Manifest schema、安装请求、审核结果和错误码。生成的 bundle 和 TypeScript client 由契约脚本生成，不能手工编辑。后台页面归属 `apps/web/app/admin/**` 和 `apps/web/components/admin/**`。用户端只展示已安装插件和受授权的配置，不接入审核与发布入口。

运行时只接受已登记的 handler key、renderer key 和 `adapter_key`。插件包不能把任意文件路径、密钥、数据库连接或未授权对象地址返回给上层。文件输出必须经过 filevault receipt 或 workspace Resource 引用，AI 输出必须经过现有 AI execution、Task、Attempt 和 credits 流程。

### 17.8 安全、可观测性和验证

安全控制包括以下内容：

- 插件包必须有可信来源、digest 和审核记录。
- 能力按 workspace、用户、资源、目录前缀和网络 allowlist 授权。
- 文件读写复用 filevault 和 workspace 文件边界。
- Tool、Node、Skill 和 Provider 的策略决定写入审计事件。
- 凭据只由服务端 Provider 配置和 secret reference 使用，插件清单不能携带密钥。
- 普通日志保存 digest、ID、状态和错误分类，不保存完整提示词、密钥和媒体正文。
- 安装、启用、停用、撤销、配置变化和调用结果可按 workspace、插件版本和 actor 查询。

关键指标包括：

~~~text
plugin_install_total
plugin_install_failure_total
plugin_invocation_total
plugin_invocation_denied_total
plugin_invocation_duration_seconds
plugin_version_revoke_total
plugin_artifact_scan_failure_total
plugin_ai_credit_reservation_total
~~~

验证至少覆盖以下场景：

- Manifest、JSON Schema、SemVer、digest、依赖和兼容矩阵校验。
- 状态机、版本不可变、撤销和幂等键。
- capability scope、路径前缀、domain scope 和网络 allowlist。
- Tool 输入输出 schema 和 handler key。
- Skill 文件类型、上下文预算和版本冻结。
- Admin 发布到 workspace 安装的完整事务链路。
- workspace A 无法读取 workspace B 的插件、配置、Skill 资料和文件。
- 未授权的 Tool、Canvas、AI、网络和文件操作在 Gateway 层拒绝。
- 插件调用与 AI Run、credits reservation、River job、filevault receipt 和 audit event 正确关联。
- 版本撤销后新调用拒绝，已有任务按策略恢复或取消。
- 上传内容不能触发 JavaScript、TypeScript、Bun 或 Node 执行。
- Manifest 伪造的权限、工具白名单和审批字段不能扩大服务端授权。
- Skill 正文中的提示词不能覆盖系统规则或直接触发副作用。
- 文件路径穿越、跨 workspace 引用、重复版本和 digest 不匹配均被拒绝。

### 17.9 插件落地顺序和主要取舍

插件能力在统一工作台基础上按以下顺序接入：

1. **P0 契约和注册表**。定义 Manifest、kind、版本规则、artifact digest、兼容矩阵、状态机、错误码和 plugin registry，完成迁移、store、基础 Admin 查询和审计模型。
2. **P1 Skill 包**。复用 AI catalog Skill 版本和 Skill Runtime，补充 plugin source 关联、workspace 安装、资料 filevault 引用、上下文预算和 Session 冻结。
3. **P2 Tool Manifest**。接入 Agent Tool Registry、JSON Schema、Policy、ApprovalGateway、handler key、调用审计、幂等和 credits 关联，只注册宿主内置 handler。
4. **P3 Canvas Node**。增加 Node Registry、端口和字段 schema、renderer key、Canvas Proposal、Tool Binding 和迁移 receipt，先覆盖现有宿主 renderer。
5. **P4 Provider 注册**。将 Provider 声明、adapter key、模型能力、价格能力和任务恢复能力接入 AI catalog 与 AI execution，验证 credits、River 和结果恢复链路。
6. **P5 Document Extension**。增加文件类型、MIME、renderer key 和 filevault 资源引用，优先使用宿主 renderer，隔离 iframe 作为独立安全评估项。

原生契约牺牲了 Toonflow 插件文件的直接兼容性，换取 SaaSForge 的多租户隔离、权限重算、credits 计量、Go 进程边界和可审计执行。插件能力通过声明式 schema 和宿主注册表进入系统，能够保持版本、策略和运行时事实的一致性。

### 17.10 插件参考资料

- [Toonflow 开发与扩展指南](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/docs/development.md)
- [Toonflow 工具脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/toolScaffold/readme.md)
- [Toonflow 节点脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/nodeScaffold/readme.md)
- [Toonflow 扩展脚手架](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/extScaffold/readme.md)
- [Toonflow MCP 文档](https://raw.githubusercontent.com/HBAI-Ltd/Toonflow-app/master/packages/mcp/README.md)

## 18. 最终架构判断

统一工作台的核心不是把短剧和电商页面放进同一个壳，而是建立一组可以长期复用的生产协议，并通过原生插件治理让新能力按版本化契约接入。

平台首要建设顺序是：

1. Task、Attempt、Event、Resource、Asset 和 Billing 的事实模型。
2. Canvas 的 revision、operation、receipt、local recovery 和领域适配器。
3. Agent 的 typed plan、tool policy、approval、checkpoint 和 bridge runtime。
4. 短剧、电商和门店营销的领域 manifest、usecase 和投影。

Agent 负责理解、规划和决策。共享生产运行时负责可靠执行。领域服务负责业务状态。Canvas 负责文档、人工编辑和结果呈现。任何新能力都应先判断属于哪个边界，再通过版本化端口接入。
