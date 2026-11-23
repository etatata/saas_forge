import { creativeAccessLost, creativeError, notifyCreativeSessionLoss } from './creative-errors.ts'
import { AuthError } from "./auth.ts"
import { marketingQuotes, type MarketingQuoteSummary, type MarketingTotalQuote, type MarketingQuoteReceipt } from "./marketing-quotes.ts"
import { recoveryError, recoveryToken, type ActionRecovery } from "./action-recovery.ts"

export type MarketingQuotePort = typeof marketingQuotes
type Pending = { kind: "quote" | "confirmation"; key: string; digest: string; quoteId: string; uncertain: boolean }
export type MarketingQuoteState = { summary: MarketingQuoteSummary | null; quote: MarketingTotalQuote | null; receipt: MarketingQuoteReceipt | null; busy: boolean; recovering: "" | "quote" | "confirmation"; error: string; recoveryBlocked: boolean }
const empty = (): MarketingQuoteState => ({ summary: null, quote: null, receipt: null, busy: false, recovering: "", error: "", recoveryBlocked: false })
const rejected = new Set(["INVALID_INPUT", "CONFLICT", "FORBIDDEN", "NOT_FOUND", "WORKSPACE_RESTRICTED", "UNAUTHENTICATED", "EMAIL_VERIFICATION_REQUIRED", "CSRF_REJECTED", "QUOTE_EXPIRED", "INSUFFICIENT_CREDITS", "MEMBER_FEE_LIMIT"])
function message(error: unknown) {
 if (error instanceof AuthError) {
  if (error.code === "STORYBOARD_UNAVAILABLE") return "该请求的技能版本尚未配置完整总报价，或报价服务暂不可用。原请求和输入已保留，请稍后重新读取。"
  if (error.code === "CONFLICT") return "产出、规格或价格已变化，请重新读取并核对摘要。"
  if (error.code === "QUOTE_EXPIRED") return "报价已过期，请重新核对摘要并获取报价。"
  if (error.code === "INSUFFICIENT_CREDITS") return "空间可用 Credits 不足，报价和输入已保留。"
 }
 return creativeError(error,"营销总报价","读取或处理")
}

export class MarketingQuoteStore {
 private workspaceId: string
 private projectId: string
 private taskId: string
 private port: MarketingQuotePort
 private state = empty()
 private listeners = new Set<() => void>()
 private request?: AbortController
 private pending?: Pending
 private disposed = false
 private recovery?: ActionRecovery
 private recoveryFactory?: () => ActionRecovery
 private restored = false
 private onAccessLost?: (error:unknown)=>boolean
 private readonly confirmationOnly: boolean
 constructor(workspaceId: string, projectId: string, taskId: string, port: MarketingQuotePort = marketingQuotes, recovery?: () => ActionRecovery, onAccessLost?: (error:unknown)=>boolean, { confirmationOnly = false } = {}) {
  this.workspaceId = workspaceId
  this.projectId = projectId
  this.taskId = taskId
  this.port = port
  this.recoveryFactory = recovery
  this.onAccessLost = onAccessLost
  this.confirmationOnly = confirmationOnly
 }
 snapshot = () => this.state
 subscribe = (fn: () => void) => { this.listeners.add(fn); return () => this.listeners.delete(fn) }
 private update(patch: Partial<MarketingQuoteState>) { if (this.disposed) return; this.state = { ...this.state, ...patch }; this.listeners.forEach(fn => fn()) }
 private restore() {
  if (this.restored) return !this.state.recoveryBlocked
  this.restored = true
  try {
   this.recovery = this.recoveryFactory?.()
   if (!this.recovery) return true
   if (this.recovery.workspaceId !== this.workspaceId) throw new Error(recoveryError)
   const saved = this.recovery.read()
   if (saved !== null) {
    const value = saved as Pending & { projectId: string; taskId: string }
    if (!value || (value.kind !== "quote" && value.kind !== "confirmation") || value.projectId !== this.projectId || value.taskId !== this.taskId || !recoveryToken(value.key) || typeof value.digest !== "string" || !/^[a-f0-9]{64}$/.test(value.digest) || (value.kind === "confirmation" ? !recoveryToken(value.quoteId) : value.quoteId !== "")) throw new Error(recoveryError)
    if (this.confirmationOnly && value.kind !== "confirmation") return true
    this.pending = { kind: value.kind, key: value.key, digest: value.digest, quoteId: value.quoteId, uncertain: true }
    this.update({ recovering: value.kind })
   }
   return true
  } catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
 }
 private remember(pending: Pending) {
  try {
   const { kind, key, digest, quoteId } = pending
   this.recovery?.write({ kind, key, digest, quoteId, projectId: this.projectId, taskId: this.taskId })
   return true
  } catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
 }
 private forget() {
  try { this.recovery?.clear(); return true }
  catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
 }
 private denyProject(error:unknown) {
  if(!creativeAccessLost(error)||error instanceof AuthError&&error.code==='UNAUTHENTICATED')return false
  this.request?.abort();this.pending=undefined;const cleared=this.forget()
  this.update({...empty(),recoveryBlocked:!cleared,error:message(error)})
  this.onAccessLost?.(error)
  return true
 }
 async loadSummary() {
  this.disposed = false
  if (!this.restore() || this.confirmationOnly || this.pending || this.state.busy || this.state.receipt) return
  const request = new AbortController(); this.request = request
  this.update({ busy: true, error: "", quote: null, summary: null })
  try {
   const summary = await this.port.summary(this.workspaceId, this.projectId, this.taskId, request.signal)
   if (request.signal.aborted || this.disposed) return
   if (summary?.videoTaskId !== this.taskId || !/^[a-f0-9]{64}$/.test(summary.digest) || !summary.plan) throw new Error("产出摘要无效，请重新读取。")
   this.update({ summary })
  } catch (error) { if (!request.signal.aborted && !this.denyProject(error)) this.update({ error: message(error) }) }
  finally { if (!request.signal.aborted) this.update({ busy: false }) }
 }
 async requestQuote() {
  if (this.disposed || this.confirmationOnly || !this.restore() || this.state.busy || this.state.receipt || this.state.quote || this.pending?.kind === "confirmation") return
  if (!this.pending) { if (!this.state.summary) return; this.pending = { kind: "quote", key: crypto.randomUUID(), digest: this.state.summary.digest, quoteId: "", uncertain: false } }
  await this.submit(this.pending)
 }
 async confirm() {
  if (this.disposed || !this.restore() || this.state.busy || this.state.receipt || this.pending?.kind === "quote") return
  if (this.confirmationOnly && !this.pending) return
  if (!this.pending) { if (!this.state.quote) return; this.pending = { kind: "confirmation", key: crypto.randomUUID(), digest: this.state.quote.summary.digest, quoteId: this.state.quote.quoteId, uncertain: false } }
  await this.submit(this.pending)
 }
 private async submit(pending: Pending) {
  if (!this.remember(pending)) return
  const request = new AbortController(); this.request = request
  this.update({ busy: true, error: "" })
  try {
   if (pending.kind === "quote") {
    const quote = await this.port.create(this.workspaceId, this.projectId, this.taskId, pending.digest, pending.key, request.signal)
    if (request.signal.aborted || this.disposed) return
    if (quote?.summary?.videoTaskId !== this.taskId || quote.summary.digest !== pending.digest || !quote.quoteId || !/^\d+$/.test(quote.maxCredits) || !Number.isFinite(Date.parse(quote.expiresAt))) throw new Error("无效报价回执")
    this.update({ quote, recovering: "" })
   } else {
    const receipt = await this.port.confirm(this.workspaceId, this.projectId, this.taskId, pending.quoteId, pending.key, request.signal)
    if (request.signal.aborted || this.disposed) return
    if (receipt?.videoTaskId !== this.taskId || receipt.quoteId !== pending.quoteId || receipt.status !== "accepted") throw new Error("无效确认回执")
    this.update({ receipt, recovering: "" })
   }
   this.pending = undefined
  } catch (error) {
   if (request.signal.aborted || this.disposed) return
   if(this.denyProject(error))return
   // Both endpoints restore committed actions before checking expiry. Quote
   // creation also checks its reviewed digest only after looking up the receipt.
   const code = error instanceof AuthError ? error.code : ""
   const requiresNewReview = code === "QUOTE_EXPIRED" || (pending.kind === "quote" && code === "CONFLICT")
   const definitive = requiresNewReview || (!pending.uncertain && rejected.has(code))
   if (definitive) { if (!this.forget()) return; this.pending = undefined }
   else pending.uncertain = true
   if(!definitive)notifyCreativeSessionLoss(error)
   this.update({ ...(requiresNewReview ? { summary: null, quote: null } : {}), recovering: definitive ? "" : pending.kind, error: definitive ? message(error) : "本次结果暂时未知。请按原请求重试恢复结果，避免重复报价或确认。" })
  } finally { if (!request.signal.aborted) this.update({ busy: false }) }
 }
 dispose() { this.disposed = true; this.request?.abort(); this.pending = undefined; this.recovery = undefined; this.restored = false; this.state = empty(); this.listeners.clear() }
}
