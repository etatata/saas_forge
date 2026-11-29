import type {
  AdminPermission,
  ConsoleGroupId,
  ConsoleSectionId,
} from "../../../packages/api-client/src/admin-console.ts"
import type { Locale } from "./i18n.ts"

export type AdminErrorCode =
  | "FORBIDDEN"
  | "NOT_FOUND"
  | "UNAUTHENTICATED"
  | "REAUTHENTICATION_REQUIRED"
  | "CONFLICT"
  | "INVALID_INPUT"
  | "SERVICE_UNAVAILABLE"
  | "EMAIL_VERIFICATION_REQUIRED"
  | "CSRF_REJECTED"
  | "ORIGIN_REJECTED"
  | "RATE_LIMITED"
  | "LAST_ADMIN_MANAGER_REQUIRED"
  | "ADMIN_SELF_CHANGE_FORBIDDEN"
  | "CATALOG_MARGIN_BLOCKED"
  | "CATALOG_COST_UNVERIFIED"
  | "CATALOG_PUBLISH_BLOCKED"
  | "CATALOG_CODE_TAKEN"
  | "INSUFFICIENT_CREDITS"
  | "UNKNOWN"

export type AdminMessageKey =
  | `navigation.groups.${ConsoleGroupId}`
  | `navigation.sections.${ConsoleSectionId}`
  | `permissions.${AdminPermission}`
  | `errors.${AdminErrorCode}`
  | `business.${string}`
  | `common.${keyof AdminCommonMessages}`

export type AdminCommonMessages = {
  productName: string
  consoleName: string
  retry: string
  loading: string
  empty: string
  noPermission: string
  accountSecurity: string
  forbidden: string
  loadMore: string
}

export type AdminMessages = {
  navigation: {
    groups: Record<ConsoleGroupId, string>
    sections: Record<ConsoleSectionId, string>
    ariaLabel: string
  }
  permissions: Record<AdminPermission, string>
  errors: Record<string, string>
  common: AdminCommonMessages
  business: Record<string, string>
}

const zhPermissions: Record<AdminPermission, string> = {
  "admin.manage": "admin 账号管理",
  "user.read": "用户查询",
  "user.manage": "用户处置",
  "operation.read": "运营参数查看",
  "operation.configure": "运营参数配置",
  "finance.configure": "财务参数配置",
  "catalog.read": "目录查看",
  "catalog.configure": "目录配置",
  "skill.publish": "技能发布",
  "route.publish": "路由发布",
  "price.publish": "价格发布",
  "ai_call.read": "AI 调用查看",
  "ai_payload.read": "AI 参数查看",
  "cost.read": "成本查看",
  "content.read": "内容查看",
  "content.configure": "内容配置",
  "content.publish": "内容发布",
  content_review: "作品内容与质量复核",
  "payment.read": "支付订单查看",
  "payment.reissue": "到账补发",
  "refund.approve": "退款审批",
  "refund.process": "渠道退款处理",
  "credits.read": "额度处置查看",
  "credits.adjust": "额度发放与调整",
  "ops_ticket.read": "工单查看",
  "ops_ticket.manage": "工单管理",
  "ops_ticket.attribute": "工单归因",
  "platform-config.read": "平台配置查看",
  "platform-config.configure": "平台配置配置",
}

const enPermissions: Record<AdminPermission, string> = {
  "admin.manage": "Admin account management",
  "user.read": "User lookup",
  "user.manage": "User actions",
  "operation.read": "View operating parameters",
  "operation.configure": "Configure operating parameters",
  "finance.configure": "Configure finance parameters",
  "catalog.read": "View catalog",
  "catalog.configure": "Configure catalog",
  "skill.publish": "Publish skills",
  "route.publish": "Publish routes",
  "price.publish": "Publish prices",
  "ai_call.read": "View AI calls",
  "ai_payload.read": "View AI payloads",
  "cost.read": "View costs",
  "content.read": "View content",
  "content.configure": "Configure content",
  "content.publish": "Publish content",
  content_review: "Review content and quality",
  "payment.read": "View payment orders",
  "payment.reissue": "Reissue payment credit",
  "refund.approve": "Approve refunds",
  "refund.process": "Process provider refunds",
  "credits.read": "View credit operations",
  "credits.adjust": "Issue and adjust credits",
  "ops_ticket.read": "View tickets",
  "ops_ticket.manage": "Manage tickets",
  "ops_ticket.attribute": "Attribute tickets",
  "platform-config.read": "View platform configuration",
  "platform-config.configure": "Configure platform settings",
}

const errors = {
  "zh-CN": {
    FORBIDDEN: "当前账号没有此操作权限。",
    NOT_FOUND: "资源不存在或你已无权访问。",
    UNAUTHENTICATED: "后台登录已失效，请重新登录。",
    REAUTHENTICATION_REQUIRED: "请先重新验证身份。",
    CONFLICT: "内容已发生变化，请刷新后核对再保存。",
    INVALID_INPUT: "请检查输入内容。",
    SERVICE_UNAVAILABLE: "服务暂不可用，请稍后重试。",
    EMAIL_VERIFICATION_REQUIRED: "请先验证邮箱。",
    CSRF_REJECTED: "安全验证已失效，请重新操作。",
    ORIGIN_REJECTED: "当前站点未获授权，请从正确入口登录。",
    RATE_LIMITED: "尝试次数过多，请稍后重试。",
    LAST_ADMIN_MANAGER_REQUIRED: "至少需要保留一个可用且持有 admin.manage 的账号。",
    ADMIN_SELF_CHANGE_FORBIDDEN: "不能修改自己的权限或停用自己的账号。",
    CATALOG_MARGIN_BLOCKED: "低于最低毛利要求，请调整价格或确认例外。",
    CATALOG_COST_UNVERIFIED: "缺少适用于当前模型的验证成本，不能发布。",
    CATALOG_PUBLISH_BLOCKED: "发布前校验未通过，请补齐缺失项后再发布。",
    CATALOG_CODE_TAKEN: "标识已被使用，请换一个标识。",
    INSUFFICIENT_CREDITS: "可用 Credits 不足，请补足额度后重试。",
    UNKNOWN: "操作失败，请稍后重试。",
  },
  "en-US": {
    FORBIDDEN: "This account is not allowed to perform this action.",
    NOT_FOUND: "The resource was not found or is no longer accessible.",
    UNAUTHENTICATED: "The admin session has expired. Sign in again.",
    REAUTHENTICATION_REQUIRED: "Reauthenticate before continuing.",
    CONFLICT: "The content changed. Refresh and review it before saving.",
    INVALID_INPUT: "Check the submitted values.",
    SERVICE_UNAVAILABLE: "The service is unavailable. Try again later.",
    EMAIL_VERIFICATION_REQUIRED: "Verify the email address first.",
    CSRF_REJECTED: "The security check expired. Try again.",
    ORIGIN_REJECTED: "This site is not authorized. Sign in from the approved entry point.",
    RATE_LIMITED: "Too many attempts. Try again later.",
    LAST_ADMIN_MANAGER_REQUIRED: "Keep at least one active account with admin.manage.",
    ADMIN_SELF_CHANGE_FORBIDDEN: "You cannot change your own permissions or disable your own account.",
    CATALOG_MARGIN_BLOCKED: "The price is below the minimum margin. Adjust it or approve an exception.",
    CATALOG_COST_UNVERIFIED: "A verified cost for the current model is required before publishing.",
    CATALOG_PUBLISH_BLOCKED: "Publication checks failed. Resolve the missing items first.",
    CATALOG_CODE_TAKEN: "That identifier is already in use. Choose another one.",
    INSUFFICIENT_CREDITS: "There are not enough credits. Add credits and try again.",
    UNKNOWN: "The operation could not be completed.",
  },
} as const

const navigation = {
  "zh-CN": {
    groups: {
      content: "内容运营",
      accounts: "用户与账号",
      ai: "AI 配置",
      billing: "账务管理",
      monitoring: "运行监控",
      support: "运营支持",
      settings: "系统设置",
    },
    sections: {
      overview: "概览",
      workspaces: "用户空间",
      users: "用户账号",
      admins: "管理员账号",
      capabilities: "AI 能力",
      providers: "AI 供应商",
      operatingParameters: "运营参数",
      platformConfig: "平台配置",
      templates: "模板管理",
      design: "站点设计",
      exploreContent: "探索内容",
      creditAdjustments: "额度发放与调整",
      orders: "支付订单",
      refunds: "退款处理",
      modelCosts: "模型成本",
      aiCalls: "AI 调用",
      tickets: "工单",
    },
    ariaLabel: "后台导航",
  },
  "en-US": {
    groups: {
      content: "Content operations",
      accounts: "Accounts",
      ai: "AI configuration",
      billing: "Billing",
      monitoring: "Monitoring",
      support: "Operations support",
      settings: "System settings",
    },
    sections: {
      overview: "Overview",
      workspaces: "Workspaces",
      users: "User accounts",
      admins: "Admin accounts",
      capabilities: "AI capabilities",
      providers: "AI providers",
      operatingParameters: "Operating parameters",
      platformConfig: "Platform configuration",
      templates: "Templates",
      design: "Site design",
      exploreContent: "Explore content",
      creditAdjustments: "Credit adjustments",
      orders: "Payment orders",
      refunds: "Refunds",
      modelCosts: "Model costs",
      aiCalls: "AI calls",
      tickets: "Tickets",
    },
    ariaLabel: "Admin navigation",
  },
} as const

const common = {
  "zh-CN": {
    productName: "SaaSForge",
    consoleName: "运营后台",
    retry: "重试",
    loading: "正在加载…",
    empty: "暂无数据。",
    noPermission: "当前账号暂无业务模块权限，请联系管理员。",
    accountSecurity: "账号与安全",
    forbidden: "当前账号无权访问此页面。",
    loadMore: "加载更多",
  },
  "en-US": {
    productName: "SaaSForge",
    consoleName: "Admin console",
    retry: "Retry",
    loading: "Loading…",
    empty: "No data.",
    noPermission: "This account has no business-module permissions.",
    accountSecurity: "Account and security",
    forbidden: "This account cannot access this page.",
    loadMore: "Load more",
  },
} as const

const business = {
  "zh-CN": {
    "users.title": "用户账号",
    "users.description": "查询用户的空间成员关系、邀请记录和最近登录。邮箱始终脱敏显示，停用后该用户下一次请求即失效，空间及其他成员不受影响，不提供所有权转移。",
    "users.searchPlaceholder": "完整邮箱或用户 ID",
    "users.searchHint": "仅支持完整邮箱或完整用户 ID 精确查询，不支持模糊匹配。",
    "users.listLabel": "用户列表",
    "users.detailLabel": "用户详情",
    "users.empty": "暂无用户。",
    "users.emptySearch": "没有找到该用户，请确认输入的是完整邮箱或用户 ID。",
    "users.select": "选择左侧用户查看详情。",
    "users.loadMore": "加载更多",
    "users.normal": "正常",
    "users.disabled": "已停用",
    "users.verified": "邮箱已验证",
    "users.unverified": "邮箱未验证",
    "users.workspacesCount": "个空间",
    "users.registeredAt": "注册于",
    "users.details.registeredAt": "注册时间",
    "users.details.email": "邮箱验证",
    "users.details.workspaces": "所属空间",
    "users.details.memberships": "空间成员关系",
    "users.details.invitations": "邀请记录",
    "users.details.logins": "最近登录（最多 20 次）",
    "users.details.noMemberships": "没有空间成员关系。",
    "users.details.noInvitations": "没有邀请记录。",
    "users.details.noLogins": "暂无登录记录。",
    "users.restore": "恢复账号",
    "users.disable": "停用账号",
    "workspaces.title": "用户空间",
    "workspaces.description": "查询用户工作空间的成员、余额和近 30 天用量。限制空间会阻止新建上传等付费或生成入口，已有内容仍可查看和导出，后台不能修改用户素材或确认报价。",
    "workspaces.searchPlaceholder": "空间名称或完整空间 ID",
    "workspaces.searchHint": "名称支持包含匹配，输入完整 ID 时精确查询。",
    "workspaces.listLabel": "空间列表",
    "workspaces.detailLabel": "空间详情",
    "workspaces.empty": "暂无用户空间。",
    "workspaces.emptySearch": "没有符合条件的空间。",
    "workspaces.select": "选择左侧空间查看详情。",
    "workspaces.normal": "正常",
    "workspaces.restricted": "已限制",
    "workspaces.members": "成员",
    "workspaces.noMembers": "该空间暂无成员。",
    "workspaces.usage": "近 30 天点数流水（自 {date}）",
    "workspaces.noUsage": "近 30 天没有点数流水。",
    "workspaces.paymentOrders": "关联支付订单",
    "workspaces.noPaymentOrders": "该空间暂无支付订单。",
    "workspaces.restrict": "限制空间",
    "workspaces.unrestrict": "解除限制",
    "admins.title": "admin 账号",
    "admins.description": "创建后台账号、调整权限和停用账号。新账号通过激活邮件自行设置密码并绑定 MFA，系统始终保留至少一个可用的 admin 账号管理员，任何人都不能修改或停用自己。",
    "admins.create": "新建 admin 账号",
    "admins.listLabel": "admin 账号列表",
    "admins.detailLabel": "admin 账号详情",
    "admins.empty": "暂无 admin 账号。",
    "admins.select": "选择左侧账号查看详情和操作记录。",
    "admins.current": "（当前账号）",
    "admins.noPermission": "无权限",
    "admins.active": "已启用",
    "admins.pending": "待激活",
    "admins.disabled": "已停用",
    "admins.permissionLegend": "权限（只能授予或移除自己持有的权限）",
    "admins.permissionUnavailable": "你未持有该权限，不能授予或移除",
    "admins.audit": "最近操作记录（最多 20 条）",
    "admins.noAudit": "暂无操作记录。",
    "admins.newTitle": "新建 admin 账号",
    "admins.newDescription": "账号创建后处于“待激活”状态，系统向该邮箱发送 24 小时内有效的激活链接，对方激活时自行设置密码并绑定 MFA，你不会看到任何密码或密钥。",
    "admins.email": "邮箱",
    "admins.reason": "操作原因（必填，将写入审计）",
    "admins.createAndSend": "创建并发送激活邮件",
    "admins.cancel": "取消",
    "admins.self": "这是当前登录的账号。不能修改自己的权限或停用自己，请由其他 admin 账号管理员操作。",
  },
  "en-US": {
    "users.title": "User accounts",
    "users.description": "Review workspace memberships, invitations, and recent sign-ins. Email addresses remain masked. Disabling a user invalidates the next request without changing ownership.",
    "users.searchPlaceholder": "Full email or user ID",
    "users.searchHint": "Use a complete email address or user ID. Partial matches are not supported.",
    "users.listLabel": "User list",
    "users.detailLabel": "User details",
    "users.empty": "No users.",
    "users.emptySearch": "No user matched. Check the complete email address or user ID.",
    "users.select": "Select a user to view details.",
    "users.loadMore": "Load more",
    "users.normal": "Normal",
    "users.disabled": "Disabled",
    "users.verified": "Email verified",
    "users.unverified": "Email unverified",
    "users.workspacesCount": "workspaces",
    "users.registeredAt": "Registered",
    "users.details.registeredAt": "Registered",
    "users.details.email": "Email verification",
    "users.details.workspaces": "Workspaces",
    "users.details.memberships": "Workspace memberships",
    "users.details.invitations": "Invitations",
    "users.details.logins": "Recent sign-ins (up to 20)",
    "users.details.noMemberships": "No workspace memberships.",
    "users.details.noInvitations": "No invitations.",
    "users.details.noLogins": "No recent sign-ins.",
    "users.restore": "Restore account",
    "users.disable": "Disable account",
    "workspaces.title": "Workspaces",
    "workspaces.description": "Review workspace members, balances, and the last 30 days of usage. Restricted workspaces cannot start paid or generated operations, while existing content remains available.",
    "workspaces.searchPlaceholder": "Workspace name or full workspace ID",
    "workspaces.searchHint": "Names support contains matching. Full IDs are matched exactly.",
    "workspaces.listLabel": "Workspace list",
    "workspaces.detailLabel": "Workspace details",
    "workspaces.empty": "No workspaces.",
    "workspaces.emptySearch": "No matching workspaces.",
    "workspaces.select": "Select a workspace to view details.",
    "workspaces.normal": "Normal",
    "workspaces.restricted": "Restricted",
    "workspaces.members": "Members",
    "workspaces.noMembers": "This workspace has no members.",
    "workspaces.usage": "Credit usage over the last 30 days (from {date})",
    "workspaces.noUsage": "No credit usage in the last 30 days.",
    "workspaces.paymentOrders": "Related payment orders",
    "workspaces.noPaymentOrders": "No payment orders for this workspace.",
    "workspaces.restrict": "Restrict workspace",
    "workspaces.unrestrict": "Remove restriction",
    "admins.title": "Admin accounts",
    "admins.description": "Create admin accounts, change permissions, and disable accounts. New accounts set a password and bind MFA through an activation email. At least one admin manager always remains available, and nobody can change or disable their own account.",
    "admins.create": "Create admin account",
    "admins.listLabel": "Admin account list",
    "admins.detailLabel": "Admin account details",
    "admins.empty": "No admin accounts.",
    "admins.select": "Select an account to view details and audit records.",
    "admins.current": "(current account)",
    "admins.noPermission": "No permissions",
    "admins.active": "Active",
    "admins.pending": "Pending activation",
    "admins.disabled": "Disabled",
    "admins.permissionLegend": "Permissions (you may grant or remove only permissions you hold)",
    "admins.permissionUnavailable": "You do not hold this permission",
    "admins.audit": "Recent audit records (up to 20)",
    "admins.noAudit": "No audit records.",
    "admins.newTitle": "Create admin account",
    "admins.newDescription": "The account starts pending activation. The recipient receives a link valid for 24 hours and sets a password and MFA. Passwords and secrets are never shown to you.",
    "admins.email": "Email",
    "admins.reason": "Reason (required and recorded in the audit)",
    "admins.createAndSend": "Create and send activation email",
    "admins.cancel": "Cancel",
    "admins.self": "This is the signed-in account. Another admin manager must change or disable it.",
  },
} as const

export const adminMessages = {
  "zh-CN": { navigation: navigation["zh-CN"], permissions: zhPermissions, errors: errors["zh-CN"], common: common["zh-CN"], business: business["zh-CN"] },
  "en-US": { navigation: navigation["en-US"], permissions: enPermissions, errors: errors["en-US"], common: common["en-US"], business: business["en-US"] },
} satisfies Record<Locale, AdminMessages>

export const adminMessageCatalog = adminMessages

export function getAdminMessages(locale: string): AdminMessages {
  return adminMessages[locale as Locale] ?? adminMessages["zh-CN"]
}

export function formatAdminMessage(template: string, params: Record<string, string | number | boolean | null | undefined> = {}): string {
  return template.replace(/\{([\w.-]+)\}/g, (token, key: string) => {
    const value = params[key]
    return value === null || value === undefined ? token : String(value)
  })
}

function readMessage(messages: AdminMessages, key: string): string | undefined {
  const [namespace, group, ...rest] = key.split(".")
  const name = rest.join(".")
  if (namespace === "navigation" && group === "groups") return messages.navigation.groups[name as ConsoleGroupId]
  if (namespace === "navigation" && group === "sections") return messages.navigation.sections[name as ConsoleSectionId]
  if (namespace === "permissions") return messages.permissions[[group, ...rest].join(".") as AdminPermission]
  if (namespace === "errors") return messages.errors[name]
  if (namespace === "business") return messages.business[[group, ...rest].join(".")]
  if (namespace === "common") return messages.common[name as keyof AdminCommonMessages]
  return undefined
}

export function getAdminMessage(locale: string, key: AdminMessageKey | string, params?: Record<string, string | number | boolean | null | undefined>): string {
  const messages = getAdminMessages(locale)
  const template = readMessage(messages, key) ?? readMessage(adminMessages["zh-CN"], key) ?? messages.errors.UNKNOWN
  return formatAdminMessage(template, params)
}

export function adminErrorMessage(locale: string, code: string, params?: Record<string, string | number | boolean | null | undefined>): string {
  return formatAdminMessage(getAdminMessages(locale).errors[code] ?? getAdminMessages(locale).errors.UNKNOWN, params)
}

export function adminPermissionMessage(locale: string, permission: string): string {
  return getAdminMessages(locale).permissions[permission as AdminPermission] ?? permission
}
