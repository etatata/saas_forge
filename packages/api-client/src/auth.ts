import { announceSessionChange } from "./session-events.ts"
import type { components } from "./schema.d.ts"
type Domain = components["schemas"]["IdentityDomain"]
export type AuthSession = components["schemas"]["Session"]
type Inputs = {
  login: components["schemas"]["LoginInput"]
  reauth: components["schemas"]["ReauthInput"]
  password: components["schemas"]["PasswordInput"]
  "email/request": components["schemas"]["EmailRequest"]
  "email/consume": components["schemas"]["EmailConsume"]
  "magic-link": { email: string; locale: "zh-CN" | "en-US" }
  logout: undefined
}
export type OAuthProvider = "google" | "github"
export type OAuthStartResult = { state: string; provider?: OAuthProvider; authorizationUrl?: string; authorizationURL?: string }
export type OAuthResult = { status: "authenticated" }
const messages: Record<string, string> = {
  CREDIT_SOURCE_UNAVAILABLE: "指定批次不能核验为本空间的非购买额度，请刷新来源后核对。",
  MARKETING_PLAN_LIMIT: "分镜超出本次后台配置的规格或产出上限，请回到创作页选择合适的技能配置并发起新请求。",
  SAMPLE_WINDOW_NO_COMPLETE_SHOT: "样片窗口内放不下第一个完整镜头，请调整分镜后再确认制作。",
  ADDITIONAL_QUOTE_REQUIRED: "当前范围超出已确认额度，请先核对并确认增量报价。",
  INSUFFICIENT_CREDITS: "可用 Credits 不足，请保留分镜并补足额度后重试。",
  QUOTE_EXPIRED: "报价已过期，请重新获取增量报价。",
  REQUEST_REGION_REQUIRED: "原请求含引用但未记录推广许可地域，请显式选择地域后重新发送请求。",
  REQUEST_REGION_MISMATCH: "分镜地域须与原请求一致；变更推广地域请发送新请求。",
  LICENSE_BLOCKED: "分镜依赖许可尚未通过或已失效，请检查用途、地域和有效期。",
  STORYBOARD_UNAVAILABLE: "分镜服务暂不可用，请稍后重试。",
  ASSET_VALIDATION_UNAVAILABLE: "素材与资料服务未配置或暂不可用，请联系管理员。",
  PROFILE_AVATAR_UNAVAILABLE: "头像上传暂不可用，请先配置本机开发私有存储。",
  LAST_OWNER_REQUIRED: "空间必须至少保留一名所有者，不能移除或降级最后所有者。",
  FORBIDDEN: "当前账号没有此操作权限。",
  NOT_FOUND: "空间不存在或你已无权访问。",
  CONFLICT: "内容已发生变化，请保留输入，刷新后核对再保存。",
  UNAUTHENTICATED: "邮箱、密码或验证码有误，或登录已失效。",
  EMAIL_VERIFICATION_REQUIRED: "请先验证邮箱，可在下方重新申请验证邮件。",
  REAUTHENTICATION_REQUIRED: "请先重新验证身份。",
  RATE_LIMITED: "尝试次数过多，请在 15 分钟后重试。",
  INVALID_INPUT: "请检查输入；邮件链接可能已过期或被使用。",
  SERVICE_UNAVAILABLE: "登录服务暂不可用，请稍后重试。",
  EMAIL_DELIVERY_UNAVAILABLE: "邮件服务暂不可用，请联系管理员。",
  CSRF_REJECTED: "安全验证已失效，请重新操作。",
  ORIGIN_REJECTED: "当前站点未获授权，请从正确入口登录。",
  WORKSPACE_RESTRICTED: "空间已被平台限制，暂不能新建上传等付费或生成操作；已有内容仍可查看和导出，如有疑问请联系平台客服。",
  LAST_ADMIN_MANAGER_REQUIRED: "至少需要保留一个可用且持有 admin.manage 的 admin 账号。",
  ADMIN_SELF_CHANGE_FORBIDDEN: "不能修改自己的权限或停用自己的账号，请由其他账号管理员操作。",
  SYSTEM_ASSETS_CLOSED: "系统资料暂未开放。",
  SYSTEM_ASSET_ARCHIVED: "该资料已下架，不能再试听或选入；已选入项目的引用保持不变。",
  SYSTEM_ASSET_NOT_PREVIEWABLE: "该资料未开放试听/预览。",
  SYSTEM_ASSET_NOT_USABLE: "该资料仅开放试听/预览，不能选入项目用于生成。",
  CATALOG_MARGIN_BLOCKED: "低于最低毛利要求，请调整价格或由财务确认例外。",
  CATALOG_COST_UNVERIFIED: "缺少适用于当前模型、账号、地域及规格的验证成本，不能发布。",
  CATALOG_PUBLISH_BLOCKED: "发布前校验未通过，请补齐缺失项后再发布。",
  CATALOG_CODE_TAKEN: "技能标识已被使用，请换一个标识。",
}
export class AuthError extends Error {
  code: string
  constructor(code: string) { super(messages[code] ?? "操作失败，请稍后重试。"); this.code = code }
}
function prefix(domain: Domain) { return domain === "admin" ? "/api/v1/admin/auth" : "/api/v1/auth" }
const options: RequestInit = { cache: "no-store", credentials: "same-origin", referrerPolicy: "origin" }
async function check(response: Response) {
  if (response.ok) return
  const error = await response.json().catch(() => null)
  throw new AuthError(typeof error?.code === "string" ? error.code : "SERVICE_UNAVAILABLE")
}
export async function getAuthSession(domain: Domain): Promise<AuthSession> {
  const response = await fetch(`${prefix(domain)}/session`, options)
  await check(response)
  return response.json()
}
export async function requestMagicLink(locale: "zh-CN" | "en-US", email: string, transport: typeof fetch = fetch): Promise<void> {
  await authRequest("merchant", "magic-link", { email, locale }, transport)
}
export async function consumeMagicLink(domain: Domain, token: string, transport: typeof fetch = fetch): Promise<OAuthResult> {
  const query = new URLSearchParams({ token })
  const result = await siteJSON(domain, `${prefix(domain)}/magic-link/consume?${query.toString()}`, "GET", undefined, {}, undefined, transport)
  announceSessionChange(domain)
  return result as OAuthResult
}
export async function startOAuth(domain: Domain, provider: OAuthProvider, redirectURI: string, codeVerifier: string, transport: typeof fetch = fetch): Promise<OAuthStartResult> {
  const query = new URLSearchParams({ redirect_uri: redirectURI, code_verifier: codeVerifier })
  const result = await siteJSON(domain, `${prefix(domain)}/oauth/${provider}/start?${query.toString()}`, "GET", undefined, {}, undefined, transport)
  return result as OAuthStartResult
}
export async function completeOAuth(domain: Domain, provider: OAuthProvider, input: { code: string; state: string; redirectURI: string; codeVerifier: string }, transport: typeof fetch = fetch): Promise<OAuthResult> {
  const query = new URLSearchParams({ code: input.code, state: input.state, redirect_uri: input.redirectURI, code_verifier: input.codeVerifier })
  const result = await siteJSON(domain, `${prefix(domain)}/oauth/${provider}/callback?${query.toString()}`, "GET", undefined, {}, undefined, transport)
  announceSessionChange(domain)
  return result as OAuthResult
}
export async function siteBlob(path: string, signal?: AbortSignal): Promise<Blob> {
  const response = await fetch(path, { ...options, signal })
  await check(response)
  return response.blob()
}
export async function siteJSON(domain: Domain, path: string, method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", body?: unknown, extraHeaders: Record<string, string> = {}, signal?: AbortSignal, transport: typeof fetch = fetch): Promise<unknown> {
  let token = ""
  if (method !== "GET") {
    const csrf = await transport(`${prefix(domain)}/csrf`, { ...options, signal })
    await check(csrf)
    const { csrfToken } = await csrf.json()
    if (typeof csrfToken !== "string" || !csrfToken) throw new AuthError("CSRF_REJECTED")
    token = csrfToken
  }
  const response = await transport(path, {
    ...options, signal, method,
    headers: { ...extraHeaders, ...(method !== "GET" ? { "Content-Type": "application/json", "X-CSRF-Token": token } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  await check(response)
  if (response.status === 204) return undefined
  if (response.status === 202) {
    const acknowledgement = await response.text()
    return acknowledgement.trim() ? JSON.parse(acknowledgement) : undefined
  }
  return await response.json()
}
export async function authRequest<T extends keyof Inputs>(domain: Domain, action: T, body: Inputs[T], transport: typeof fetch = fetch): Promise<T extends "login" ? AuthSession : void> {
  const result = await siteJSON(domain, `${prefix(domain)}/${action}`, "POST", body, {}, undefined, transport)
  if(action === "login" || action === "logout" || action === "password" || (action === "email/consume" && (body as Inputs["email/consume"])?.purpose === "reset_password")) announceSessionChange(domain)
  return result as T extends "login" ? AuthSession : void
}
