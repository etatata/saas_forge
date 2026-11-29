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
  },
} as const

export const adminMessages = {
  "zh-CN": { navigation: navigation["zh-CN"], permissions: zhPermissions, errors: errors["zh-CN"], common: common["zh-CN"] },
  "en-US": { navigation: navigation["en-US"], permissions: enPermissions, errors: errors["en-US"], common: common["en-US"] },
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
