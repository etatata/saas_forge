import type { components, paths } from "./schema.d.ts"
import { AuthError, siteJSON } from "./auth.ts"
type Schemas = components["schemas"]
export type AdminPermission = Schemas["AdminPermission"]
export type AdminAccount = Schemas["AdminAccount"]
export type AdminAccountPage = Schemas["AdminAccountPage"]
export type AdminAccountDetail = Schemas["AdminAccountDetail"]
export type AdminActivationEnrollment = Schemas["AdminActivationEnrollment"]
export type MerchantUserSummary = Schemas["MerchantUserSummary"]
export type MerchantUserPage = Schemas["MerchantUserPage"]
export type MerchantUserDetail = Schemas["MerchantUserDetail"]
export type AdminWorkspacePage = Schemas["AdminWorkspacePage"]
export type AdminWorkspaceDetail = Schemas["AdminWorkspaceDetail"]
export type AdminWorkspaceTaskPage = Schemas["AdminWorkspaceTaskPage"]
export type AdminVideoTaskOutcomeSummary = Schemas["AdminVideoTaskOutcomeSummary"]
export type AdminVideoTaskTimeline = Schemas["AdminVideoTaskTimeline"]
export type AdminAICallDetail = paths["/admin/ai-calls/{attemptId}"]["get"]["responses"][200]["content"]["application/json"]
export type AdminAICallPage = paths["/admin/ai-calls"]["get"]["responses"][200]["content"]["application/json"]
type AICallCostsOperation = paths["/admin/ai-calls/{attemptId}/costs"]["get"]
export type AdminAICallCosts = AICallCostsOperation["responses"][200]["content"]["application/json"]
export type AdminAICallCostPurpose = AICallCostsOperation["parameters"]["query"]["purpose"]
export type AdminCostPeriod = paths["/admin/model-costs"]["get"]["responses"][200]["content"]["application/json"]
export type AdminTaskReportRequest = paths["/admin/video-task-reports"]["post"]["requestBody"]["content"]["application/json"]
export type AdminTaskReport = paths["/admin/video-task-reports"]["post"]["responses"][201]["content"]["application/json"]
export type AdminTaskReportPage = paths["/admin/video-task-reports/{reportId}"]["get"]["responses"][200]["content"]["application/json"]
type TaskExportOperation = paths["/admin/video-task-reports/{reportId}/exports"]["post"]
export type AdminTaskExportRequest = TaskExportOperation["requestBody"]["content"]["application/json"]
export type AdminTaskExport = TaskExportOperation["responses"][201]["content"]["application/json"]
export type AdminTicket = Schemas["AdminTicket"]
export type AdminTicketInput = Schemas["AdminTicketInput"]
export type AdminTicketAttributionInput = Schemas["AdminTicketAttributionInput"]

export type AdminPaymentOrder = Schemas["AdminPaymentOrder"]
export type AdminPaymentReceipt = Schemas["AdminPaymentReceipt"]
export type AdminRefund = Schemas["AdminRefund"]
export type AdminRefundResult = Schemas["AdminRefundResultInput"]

export const permissionLabels: Record<AdminPermission, string> = {
  "admin.manage": "admin 账号管理", "merchant.read": "商家查询", "merchant.manage": "商家处置",
  "operation.read": "运营参数查看", "operation.configure": "运营参数配置", "finance.configure": "财务参数配置",
  "catalog.read": "目录查看", "catalog.configure": "目录配置",
  "skill.publish": "技能发布", "route.publish": "路由发布", "price.publish": "价格发布",
  "video_task.read": "视频任务查看", "ai_call.read": "AI 调用查看", "ai_payload.read": "AI 参数查看", "cost.read": "成本查看", "task_monitor.export": "任务监控导出",
  "content.read": "内容查看", "content.configure": "内容配置", "content.publish": "内容发布", "content_review": "作品内容与质量复核",
  "payment.read": "支付订单查看", "payment.reissue": "到账补发", "refund.approve": "退款审批", "refund.process": "渠道退款处理",
  "credits.read": "额度处置查看", "credits.adjust": "额度发放与调整", "task_input.manage": "任务补件与审核",
  "ops_ticket.read": "工单查看", "ops_ticket.manage": "工单管理", "ops_ticket.attribute": "工单归因",
  "platform-config.read": "平台配置查看", "platform-config.configure": "平台配置配置",
}
export const consoleGroupDefinitions = [
  { id: "skills", label: "技能管理" },
  { id: "content", label: "内容运营" },
  { id: "accounts", label: "商家与账号" },
  { id: "ai", label: "AI 配置" },
  { id: "billing", label: "账务管理" },
  { id: "monitoring", label: "任务监控" },
  { id: "support", label: "运营支持" },
  { id: "settings", label: "系统设置" },
] as const
export type ConsoleGroupId = (typeof consoleGroupDefinitions)[number]["id"]
export type ConsoleSection = { href: string; label: string; permission: AdminPermission | null; group: ConsoleGroupId | null; available?: boolean }
const sections: readonly ConsoleSection[] = [
  { href: "/admin", label: "概览", permission: null, group: null },
  { href: "/admin/workspaces", label: "商家空间", permission: "merchant.read", group: "accounts" },
  { href: "/admin/users", label: "用户账号", permission: "merchant.read", group: "accounts" },
  { href: "/admin/admins", label: "管理员账号", permission: "admin.manage", group: "accounts" },
  { href: "/admin/capabilities", label: "AI 能力", permission: "catalog.read", group: "ai" },
  { href: "/admin/providers", label: "AI 供应商", permission: "catalog.read", group: "ai" },
  { href: "/admin/operating-parameters", label: "运营参数", permission: "operation.read", group: "settings" },
  { href: "/admin/platform-config", label: "平台配置", permission: "platform-config.read", group: "settings" },
  { href: "/admin/skills", label: "技能列表", permission: "catalog.read", group: "skills" },
  { href: "/admin/templates", label: "模板管理", permission: "content.read", group: "content" },
  { href: "/admin/design", label: "站点设计", permission: "content.configure", group: "content" },
  { href: "/admin/explore-content", label: "探索内容", permission: "content.read", group: "content" },
  { href: "/admin/system-assets", label: "系统资料", permission: "content.read", group: "content" },
  { href: "/admin/credit-adjustments", label: "额度发放与调整", permission: "credits.read", group: "billing" },
  { href: "/admin/orders", label: "支付订单", permission: "payment.read", group: "billing" },
  { href: "/admin/refunds", label: "退款处理", permission: "payment.read", group: "billing" },
  { href: "/admin/model-costs", label: "模型成本", permission: "cost.read", group: "billing" },
  { href: "/admin/video-tasks", label: "视频任务", permission: "video_task.read", group: "monitoring" },
  { href: "/admin/ai-calls", label: "AI 调用", permission: "ai_call.read", group: "monitoring" },
  { href: "/admin/tickets", label: "工单", permission: "ops_ticket.read", group: "support" },
]
export function consoleSections(permissions: readonly string[]): ConsoleSection[] {
  return sections.filter(section => section.permission === null || permissions.includes(section.permission))
}
export function consoleNavigationGroups(permissions: readonly string[]) {
  const visible = consoleSections(permissions)
  return consoleGroupDefinitions.flatMap(group => {
    const items = visible.filter(section => section.group === group.id)
    return items.length ? [{ ...group, items }] : []
  })
}

const base = "/api/v1/admin"
const id = (value: string) => encodeURIComponent(value)
function page(path: string, query: string, cursor: string | null) {
  const q = new URLSearchParams({ limit: "20" })
  if (query) q.set("q", query)
  if (cursor) q.set("cursor", cursor)
  return `${base}/${path}?${q}`
}
const get = async <T>(path: string, signal?: AbortSignal) => await siteJSON("admin", path, "GET", undefined, {}, signal) as T
const post = async <T>(path: string, body: unknown, signal?: AbortSignal) => await siteJSON("admin", path, "POST", body, {}, signal) as T

export const adminConsoleAPI = {
  content: (signal?: AbortSignal) => get<{ items: unknown[] }>(`${base}/catalog/templates`, signal),
  admins: (cursor: string | null, signal?: AbortSignal) => get<AdminAccountPage>(page("admins", "", cursor), signal),
  admin: (adminId: string, signal?: AbortSignal) => get<AdminAccountDetail>(`${base}/admins/${id(adminId)}`, signal),
  provision: (email: string, permissions: AdminPermission[], reason: string, signal?: AbortSignal) => post<AdminAccount>(`${base}/admins`, { email, permissions, reason } satisfies Schemas["AdminProvisionInput"], signal),
  setPermissions: (adminId: string, permissions: AdminPermission[], reason: string, signal?: AbortSignal) => post<AdminAccount>(`${base}/admins/${id(adminId)}/permissions`, { permissions, reason } satisfies Schemas["AdminPermissionsInput"], signal),
  setAdminStatus: (adminId: string, disabled: boolean, reason: string, signal?: AbortSignal) => post<AdminAccount>(`${base}/admins/${id(adminId)}/${disabled ? "disable" : "restore"}`, { reason } satisfies Schemas["ConsoleReasonInput"], signal),
  resendActivation: (adminId: string, signal?: AbortSignal) => post<AdminAccount>(`${base}/admins/${id(adminId)}/activation`, {} satisfies Schemas["ConsoleOptionalReasonInput"], signal),
  merchantUsers: (query: string, cursor: string | null, signal?: AbortSignal) => get<MerchantUserPage>(page("merchant-users", query, cursor), signal),
  merchantUser: (userId: string, signal?: AbortSignal) => get<MerchantUserDetail>(`${base}/merchant-users/${id(userId)}`, signal),
  setMerchantUserStatus: (userId: string, disabled: boolean, reason: string, signal?: AbortSignal) => post<MerchantUserSummary>(`${base}/merchant-users/${id(userId)}/${disabled ? "disable" : "restore"}`, { reason } satisfies Schemas["ConsoleReasonInput"], signal),
  workspaces: (query: string, cursor: string | null, signal?: AbortSignal) => get<AdminWorkspacePage>(page("workspaces", query, cursor), signal),
  workspace: (workspaceId: string, signal?: AbortSignal) => get<AdminWorkspaceDetail>(`${base}/workspaces/${id(workspaceId)}`, signal),
  workspaceTasks: (workspaceId: string, cursor: string | null, signal?: AbortSignal) => get<AdminWorkspaceTaskPage>(page(`workspaces/${id(workspaceId)}/video-tasks`, "", cursor), signal),
  videoTasks: (filters: URLSearchParams, cursor: string | null, signal?: AbortSignal) => {
    const query = new URLSearchParams(filters)
    if (cursor) query.set("cursor", cursor)
    return get<AdminWorkspaceTaskPage>(`${base}/video-tasks?${query}`, signal)
  },
  videoTaskSummary: (filters: URLSearchParams, signal?: AbortSignal) => get<AdminVideoTaskOutcomeSummary>(`${base}/video-tasks/summary?${filters}`, signal),
  videoTaskTimeline: (taskId: string, cursor: string | null, signal?: AbortSignal) => get<AdminVideoTaskTimeline>(page(`video-tasks/${id(taskId)}`, "", cursor), signal),
  createVideoTaskReport: async (input: AdminTaskReportRequest, key: string) =>
    await siteJSON("admin", `${base}/video-task-reports`, "POST", input, { "Idempotency-Key": key }) as AdminTaskReport,
  videoTaskReport: (reportId: string, signal?: AbortSignal) =>
    get<AdminTaskReportPage>(`${base}/video-task-reports/${id(reportId)}?limit=1`, signal),
  prepareTaskExport: (reportId: string, input: AdminTaskExportRequest, signal?: AbortSignal) =>
    post<AdminTaskExport>(`${base}/video-task-reports/${id(reportId)}/exports`, input, signal),
  taskExportDownloadURL: (reportId: string, exportId: string) =>
    `${base}/video-task-reports/${id(reportId)}/exports/${id(exportId)}`,
  aiCalls: (query: URLSearchParams, signal?: AbortSignal) => get<AdminAICallPage>(`${base}/ai-calls?${query}`, signal),
  aiCallDetail: (attemptId: string, workspaceId: string, after: string | null, signal?: AbortSignal) => {
    const query = new URLSearchParams()
    if (workspaceId) query.set("workspaceId", workspaceId)
    if (after) query.set("after", after)
    return get<AdminAICallDetail>(`${base}/ai-calls/${id(attemptId)}${query.size ? `?${query}` : ""}`, signal)
  },
  aiCallCosts: (attemptId: string, workspaceId: string, purpose: AdminAICallCostPurpose, context: string, signal?: AbortSignal) => {
    const query = new URLSearchParams(context)
    query.set("purpose", purpose)
    if (workspaceId) query.set("workspaceId", workspaceId)
    return get<AdminAICallCosts>(`${base}/ai-calls/${id(attemptId)}/costs?${query}`, signal)
  },
  modelCosts: (query: URLSearchParams, signal?: AbortSignal) => get<AdminCostPeriod>(`${base}/model-costs?${query}`, signal),
  paymentOrder: (orderId: string, signal?: AbortSignal) => get<AdminPaymentOrder>(`${base}/payment-orders/${id(orderId)}`, signal),
  workspacePaymentOrders: (workspaceId: string, signal?: AbortSignal) => get<{ items: AdminPaymentOrder[] }>(`${base}/workspaces/${id(workspaceId)}/payment-orders`, signal),
  refund: (refundId: string, signal?: AbortSignal) => get<AdminRefund>(`${base}/refunds/${id(refundId)}`, signal),
  reissuePayment: (orderId: string, signal?: AbortSignal) => post<AdminPaymentReceipt>(`${base}/payment-orders/${id(orderId)}/reissue`, {}, signal),
  approveRefund: (refundId: string, approved: boolean, signal?: AbortSignal) => post<AdminRefund>(`${base}/refunds/${id(refundId)}/approve`, { approved }, signal),
  recordRefundResult: (refundId: string, input: AdminRefundResult, signal?: AbortSignal) => post<AdminRefund>(`${base}/refunds/${id(refundId)}/result`, input, signal),
  tickets: (workspaceId: string, taskId: string, signal?: AbortSignal) => {
    const query = new URLSearchParams()
    if (workspaceId) query.set("workspaceId", workspaceId)
    if (taskId) query.set("taskId", taskId)
    return get<{ items: AdminTicket[] }>(`${base}/tickets?${query}`, signal)
  },
  createTicket: async (input: AdminTicketInput, key: string) =>
    await siteJSON("admin", `${base}/tickets`, "POST", input, { "Idempotency-Key": key }) as AdminTicket,
  attributeTicket: async (ticketId: string, input: AdminTicketAttributionInput, key: string) =>
    await siteJSON("admin", `${base}/tickets/${id(ticketId)}/attributions`, "POST", input, { "Idempotency-Key": key }) as Schemas["AdminTicketAttribution"],
  ticketAttributions: (ticketId: string, revision: string, signal?: AbortSignal) => {
    const query = revision ? `?failureRevision=${id(revision)}` : ""
    return get<{ items: Schemas["AdminTicketAttribution"][] }>(`${base}/tickets/${id(ticketId)}/attributions${query}`, signal)
  },
  restrictWorkspace: (workspaceId: string, restricted: boolean, reason: string, signal?: AbortSignal) => post<AdminWorkspaceDetail>(`${base}/workspaces/${id(workspaceId)}/${restricted ? "restrict" : "unrestrict"}`, { reason } satisfies Schemas["ConsoleReasonInput"], signal),
}

export async function startAdminActivation(token: string, signal?: AbortSignal): Promise<AdminActivationEnrollment> {
  return await post<AdminActivationEnrollment>(`${base}/auth/activation/start`, { token } satisfies Schemas["AdminActivationTokenInput"], signal)
}
export async function completeAdminActivation(token: string, newPassword: string, code: string, signal?: AbortSignal): Promise<void> {
  await post<void>(`${base}/auth/activation/complete`, { token, newPassword, code } satisfies Schemas["AdminActivationCompleteInput"], signal)
}

// A rejected or cancelled step-up keeps the original server error for the caller.
export async function runWithStepUp<T>(action: () => Promise<T>, reauthenticate: () => Promise<boolean>): Promise<T> {
  try { return await action() } catch (error) {
    if (!(error instanceof AuthError) || error.code !== "REAUTHENTICATION_REQUIRED" || !await reauthenticate()) throw error
    return await action()
  }
}
