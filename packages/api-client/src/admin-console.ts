import type { components, paths } from "./schema.d.ts"
import { AuthError, siteJSON } from "./auth.ts"
type Schemas = components["schemas"]
export type AdminPermission = Schemas["AdminPermission"]
export type AdminAccount = Schemas["AdminAccount"]
export type AdminAccountPage = Schemas["AdminAccountPage"]
export type AdminAccountDetail = Schemas["AdminAccountDetail"]
export type AdminActivationEnrollment = Schemas["AdminActivationEnrollment"]
export type UserSummary = Schemas["UserSummary"]
export type UserPage = Schemas["UserPage"]
export type UserDetail = Schemas["UserDetail"]
export type AdminWorkspacePage = Schemas["AdminWorkspacePage"]
export type AdminWorkspaceDetail = Schemas["AdminWorkspaceDetail"]
export type AdminAICallDetail = paths["/admin/ai-calls/{attemptId}"]["get"]["responses"][200]["content"]["application/json"]
export type AdminAICallPage = paths["/admin/ai-calls"]["get"]["responses"][200]["content"]["application/json"]
type AICallCostsOperation = paths["/admin/ai-calls/{attemptId}/costs"]["get"]
export type AdminAICallCosts = AICallCostsOperation["responses"][200]["content"]["application/json"]
export type AdminAICallCostPurpose = AICallCostsOperation["parameters"]["query"]["purpose"]
export type AdminCostPeriod = paths["/admin/model-costs"]["get"]["responses"][200]["content"]["application/json"]
export type AdminTicket = Schemas["AdminTicket"]
export type AdminTicketInput = Schemas["AdminTicketInput"]
export type AdminTicketAttributionInput = Schemas["AdminTicketAttributionInput"]

export type AdminPaymentOrder = Schemas["AdminPaymentOrder"]
export type AdminPaymentReceipt = Schemas["AdminPaymentReceipt"]
export type AdminRefund = Schemas["AdminRefund"]
export type AdminRefundResult = Schemas["AdminRefundResultInput"]

/**
 * Permission identifiers are transport values. Their display names live in
 * the Web message catalog so the API client does not choose a locale.
 */
export const adminPermissionDefinitions = [
  "admin.manage", "user.read", "user.manage", "operation.read", "operation.configure", "finance.configure",
  "catalog.read", "catalog.configure", "skill.publish", "route.publish", "price.publish",
  "ai_call.read", "ai_payload.read", "cost.read", "content.read", "content.configure", "content.publish", "content_review",
  "payment.read", "payment.reissue", "refund.approve", "refund.process", "credits.read", "credits.adjust",
  "ops_ticket.read", "ops_ticket.manage", "ops_ticket.attribute", "platform-config.read", "platform-config.configure",
] as const satisfies readonly AdminPermission[]

export type AdminPermissionMessageKey = `permissions.${AdminPermission}`

/**
 * Kept for compatibility with existing console consumers while the UI is
 * migrated to the locale-aware message catalog.
 */
export const permissionLabels: Record<AdminPermission, string> = {
  "admin.manage": "admin 账号管理", "user.read": "用户查询", "user.manage": "用户处置",
  "operation.read": "运营参数查看", "operation.configure": "运营参数配置", "finance.configure": "财务参数配置",
  "catalog.read": "目录查看", "catalog.configure": "目录配置",
  "skill.publish": "技能发布", "route.publish": "路由发布", "price.publish": "价格发布",
  "ai_call.read": "AI 调用查看", "ai_payload.read": "AI 参数查看", "cost.read": "成本查看",
  "content.read": "内容查看", "content.configure": "内容配置", "content.publish": "内容发布", "content_review": "作品内容与质量复核",
  "payment.read": "支付订单查看", "payment.reissue": "到账补发", "refund.approve": "退款审批", "refund.process": "渠道退款处理",
  "credits.read": "额度处置查看", "credits.adjust": "额度发放与调整",
  "ops_ticket.read": "工单查看", "ops_ticket.manage": "工单管理", "ops_ticket.attribute": "工单归因",
  "platform-config.read": "平台配置查看", "platform-config.configure": "平台配置配置",
}
export const consoleGroupDefinitions = [
  { id: "content", labelKey: "navigation.groups.content", label: "内容运营" },
  { id: "accounts", labelKey: "navigation.groups.accounts", label: "用户与账号" },
  { id: "ai", labelKey: "navigation.groups.ai", label: "AI 配置" },
  { id: "billing", labelKey: "navigation.groups.billing", label: "账务管理" },
  { id: "monitoring", labelKey: "navigation.groups.monitoring", label: "运行监控" },
  { id: "support", labelKey: "navigation.groups.support", label: "运营支持" },
  { id: "settings", labelKey: "navigation.groups.settings", label: "系统设置" },
] as const
export type ConsoleGroupId = (typeof consoleGroupDefinitions)[number]["id"]
export type ConsoleGroupLabelKey = (typeof consoleGroupDefinitions)[number]["labelKey"]
export const consoleSectionDefinitions = [
  { id: "overview", href: "/admin", labelKey: "navigation.sections.overview", label: "概览", permission: null, group: null },
  { id: "workspaces", href: "/admin/workspaces", labelKey: "navigation.sections.workspaces", label: "用户空间", permission: "user.read", group: "accounts" },
  { id: "users", href: "/admin/users", labelKey: "navigation.sections.users", label: "用户账号", permission: "user.read", group: "accounts" },
  { id: "admins", href: "/admin/admins", labelKey: "navigation.sections.admins", label: "管理员账号", permission: "admin.manage", group: "accounts" },
  { id: "capabilities", href: "/admin/capabilities", labelKey: "navigation.sections.capabilities", label: "AI 能力", permission: "catalog.read", group: "ai" },
  { id: "providers", href: "/admin/providers", labelKey: "navigation.sections.providers", label: "AI 供应商", permission: "catalog.read", group: "ai" },
  { id: "operatingParameters", href: "/admin/operating-parameters", labelKey: "navigation.sections.operatingParameters", label: "运营参数", permission: "operation.read", group: "settings" },
  { id: "platformConfig", href: "/admin/platform-config", labelKey: "navigation.sections.platformConfig", label: "平台配置", permission: "platform-config.read", group: "settings" },
  { id: "templates", href: "/admin/templates", labelKey: "navigation.sections.templates", label: "模板管理", permission: "content.read", group: "content" },
  { id: "design", href: "/admin/design", labelKey: "navigation.sections.design", label: "站点设计", permission: "content.configure", group: "content" },
  { id: "exploreContent", href: "/admin/explore-content", labelKey: "navigation.sections.exploreContent", label: "探索内容", permission: "content.read", group: "content" },
  { id: "creditAdjustments", href: "/admin/credit-adjustments", labelKey: "navigation.sections.creditAdjustments", label: "额度发放与调整", permission: "credits.read", group: "billing" },
  { id: "orders", href: "/admin/orders", labelKey: "navigation.sections.orders", label: "支付订单", permission: "payment.read", group: "billing" },
  { id: "refunds", href: "/admin/refunds", labelKey: "navigation.sections.refunds", label: "退款处理", permission: "payment.read", group: "billing" },
  { id: "modelCosts", href: "/admin/model-costs", labelKey: "navigation.sections.modelCosts", label: "模型成本", permission: "cost.read", group: "billing" },
  { id: "aiCalls", href: "/admin/ai-calls", labelKey: "navigation.sections.aiCalls", label: "AI 调用", permission: "ai_call.read", group: "monitoring" },
  { id: "tickets", href: "/admin/tickets", labelKey: "navigation.sections.tickets", label: "工单", permission: "ops_ticket.read", group: "support" },
] as const
export type ConsoleSectionId = (typeof consoleSectionDefinitions)[number]["id"]
export type ConsoleSectionLabelKey = (typeof consoleSectionDefinitions)[number]["labelKey"]
export type ConsoleSection = (typeof consoleSectionDefinitions)[number] & { available?: boolean }
const sections: readonly ConsoleSection[] = [
  ...consoleSectionDefinitions,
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
  users: (query: string, cursor: string | null, signal?: AbortSignal) => get<UserPage>(page("users", query, cursor), signal),
  user: (userId: string, signal?: AbortSignal) => get<UserDetail>(`${base}/users/${id(userId)}`, signal),
  setUserStatus: (userId: string, disabled: boolean, reason: string, signal?: AbortSignal) => post<UserSummary>(`${base}/users/${id(userId)}/${disabled ? "disable" : "restore"}`, { reason } satisfies Schemas["ConsoleReasonInput"], signal),
  workspaces: (query: string, cursor: string | null, signal?: AbortSignal) => get<AdminWorkspacePage>(page("workspaces", query, cursor), signal),
  workspace: (workspaceId: string, signal?: AbortSignal) => get<AdminWorkspaceDetail>(`${base}/workspaces/${id(workspaceId)}`, signal),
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
