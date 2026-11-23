import { recoveryError, recoveryToken, type ActionRecovery } from "./action-recovery.ts"
import { AuthError } from "./auth.ts"
import { creativeAccessLost, creativeError } from "./creative-errors.ts"
import { waitRecoveryQuotes, type MarketingQuoteReceipt, type WaitRecoveryOffer, type WaitRecoveryPage, type WaitRecoveryPort, type WaitRecoveryQuote, type WaitRecoveryQuoteInput } from "./marketing-quotes.ts"

type Action = { taskId: string; key: string } & (
  | { kind: "quote"; input: WaitRecoveryQuoteInput }
  | { kind: "confirmation"; quoteId: string }
)
type State = WaitRecoveryPage & {
  taskId: string
  offer: WaitRecoveryOffer | null
  quote: WaitRecoveryQuote | null
  receipt: MarketingQuoteReceipt | null
  recovering: Action["kind"] | ""
  busy: boolean
  error: string
  recoveryBlocked: boolean
}
const empty = (): State => ({ items: [], nextCursor: null, taskId: "", offer: null, quote: null, receipt: null, recovering: "", busy: false, error: "", recoveryBlocked: false })
const uuid = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
const quoteId = /^wait-recovery-[a-f0-9]{64}$/
const revision = /^(0|[1-9][0-9]{0,18})$/
const nonnegative = (value: unknown) => typeof value === "string" && revision.test(value)
const identifier = (value: unknown): value is string => typeof value === "string" && uuid.test(value)
const validStoryboardRevision = (value: unknown) => value === undefined || (nonnegative(value) && value !== "0")

function restoreAction(raw: unknown, project: string): Action | undefined {
  if (raw === null) return undefined
  const saved = raw as { projectId?: unknown; taskId?: unknown; key?: unknown; kind?: unknown; input?: WaitRecoveryQuoteInput; quoteId?: unknown }
  if (!saved || saved.projectId !== project || !identifier(saved.taskId) || !recoveryToken(saved.key)) throw new Error(recoveryError)
  const { taskId, key, input } = saved
  if (saved.kind === "quote" && input && identifier(input.expiryEventId) && nonnegative(input.projectRevision) && validStoryboardRevision(input.storyboardRevision)) {
    return { kind: "quote", taskId, key, input: { expiryEventId: input.expiryEventId, projectRevision: input.projectRevision, ...(input.storyboardRevision ? { storyboardRevision: input.storyboardRevision } : {}) } }
  }
  if (saved.kind === "confirmation" && typeof saved.quoteId === "string" && quoteId.test(saved.quoteId)) {
    return { kind: "confirmation", taskId, key, quoteId: saved.quoteId }
  }
  throw new Error(recoveryError)
}

function recoveryMessage(error: unknown) {
  if (error instanceof AuthError) {
    if (error.code === "QUOTE_EXPIRED") return "余量报价已过期，请重新核对任务并获取报价。"
    if (error.code === "CONFLICT") return "当前任务的余量已变化或仍在核对。请刷新到期任务后再试。"
    if (error.code === "INSUFFICIENT_CREDITS") return "空间可用 Credits 不足。补充额度后可按原确认重试。"
    if (error.code === "MARKETING_PLAN_LIMIT" || error.code === "ADDITIONAL_QUOTE_REQUIRED") return error.message
  }
  return creativeError(error, "到期任务", "核对")
}

export class WaitRecoveryStore {
  private state = empty()
  private listeners = new Set<() => void>()
  private active = false
  private request?: AbortController
  private recovery?: ActionRecovery
  private action?: Action
  private readonly workspace: string
  private readonly project: string
  private readonly journal: () => ActionRecovery
  private readonly port: WaitRecoveryPort

  constructor(workspace: string, project: string, journal: () => ActionRecovery, port: WaitRecoveryPort = waitRecoveryQuotes) {
    this.workspace = workspace
    this.project = project
    this.journal = journal
    this.port = port
  }

  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => this.listeners.delete(listener) }

  private update(patch: Partial<State>) {
    if (!this.active) return
    this.state = { ...this.state, ...patch }
    this.listeners.forEach(listener => listener())
  }

  async activate() {
    this.active = true
    try {
      this.recovery = this.journal()
      if (this.recovery.workspaceId !== this.workspace) throw new Error(recoveryError)
      this.action = restoreAction(this.recovery.read(), this.project)
      if (this.action) this.update({ taskId: this.action.taskId, recovering: this.action.kind })
    } catch {
      this.update({ recoveryBlocked: true, error: recoveryError })
    }
    await this.load()
  }

  dispose() {
    this.active = false
    this.request?.abort()
    this.request = undefined
    this.action = undefined
    this.recovery = undefined
    this.state = empty()
  }

  private async read<T>(work: (signal: AbortSignal) => Promise<T>, receive: (value: T) => void, onError: (error: unknown) => void) {
    if (!this.active || this.state.busy) return
    const request = new AbortController()
    this.request = request
    this.update({ busy: true, ...(!this.state.recoveryBlocked ? { error: "" } : {}) })
    try {
      const result = await work(request.signal)
      if (!request.signal.aborted) receive(result)
    } catch (error) {
      if (!request.signal.aborted) onError(error)
    } finally {
      if (!request.signal.aborted) this.update({ busy: false })
    }
  }

  async load(more = false) {
    const cursor = more ? this.state.nextCursor : null
    if (more && !cursor) return
    await this.read(signal => this.port.list(this.workspace, this.project, cursor, signal), page => {
      this.update({ items: more ? [...this.state.items, ...page.items] : page.items, nextCursor: page.nextCursor })
    }, error => {
      const quiet = error instanceof AuthError && error.code === "FORBIDDEN" && !this.action && !this.state.items.length
      if (this.denyAccess(error, quiet)) return
      if (!more) this.update({ items: [], nextCursor: null })
      if (!this.state.recoveryBlocked) this.update({ error: recoveryMessage(error) })
    })
  }

  async choose(taskId: string, source: "discovery" | "task_status" = "discovery") {
    if (!this.active || this.state.busy || this.state.recovering || this.state.recoveryBlocked || this.state.quote || !identifier(taskId)) return
    if (source === "discovery" && !this.state.items.some(item => item.videoTaskId === taskId)) return
    this.update({ taskId, offer: null, receipt: null })
    await this.read(signal => this.port.offer(this.workspace, this.project, taskId, signal), offer => {
      if (offer?.videoTaskId !== taskId || !identifier(offer.expiryEventId) || !nonnegative(offer.projectRevision) || !validStoryboardRevision(offer.storyboardRevision)) throw new Error("invalid offer")
      this.update({ offer })
    }, error => {
      if (!this.denyAccess(error)) this.update({ error: recoveryMessage(error) })
    })
  }

  dismiss() {
    if (!this.active || this.state.busy || this.state.recovering || !this.clearAction()) return
    this.update({ taskId: "", offer: null, quote: null, error: "" })
    void this.load()
  }

  async requestQuote() {
    const offer = this.state.offer
    if (!offer || this.state.quote || this.state.recovering) return
    const input: WaitRecoveryQuoteInput = { expiryEventId: offer.expiryEventId, projectRevision: offer.projectRevision, ...(offer.storyboardRevision ? { storyboardRevision: offer.storyboardRevision } : {}) }
    await this.submit({ kind: "quote", taskId: offer.videoTaskId, key: crypto.randomUUID(), input })
  }

  async confirm() {
    const quote = this.state.quote
    if (quote?.status !== "open" || this.state.recovering) return
    await this.submit({ kind: "confirmation", taskId: this.state.taskId, key: crypto.randomUUID(), quoteId: quote.quoteId })
  }

  async retry() {
    if (this.state.recovering && this.action) await this.submit(this.action)
  }

  private clearAction() {
    try {
      if (!this.recovery) throw new Error(recoveryError)
      this.recovery.clear()
      this.action = undefined
      return true
    } catch {
      this.update({ recoveryBlocked: true, error: recoveryError })
      return false
    }
  }

  private async submit(action: Action) {
    if (!this.active || this.state.busy || this.state.recoveryBlocked || !this.recovery) return
    try {
      this.recovery.write({ ...action, projectId: this.project })
      this.action = action
    } catch {
      this.update({ recoveryBlocked: true, error: recoveryError })
      return
    }
    if (action.kind === "quote") {
      await this.read(signal => this.port.create(this.workspace, this.project, action.taskId, action.input, action.key, signal), quote => {
        if (!quote || !quoteId.test(quote.quoteId) || !nonnegative(quote.maxCredits) || !Number.isFinite(Date.parse(quote.expiresAt))) throw new Error("invalid quote")
        this.update({ quote, recovering: "" })
      }, error => this.submitError(action, error))
    } else {
      await this.read(signal => this.port.confirm(this.workspace, this.project, action.taskId, action.quoteId, action.key, signal), receipt => {
        if (receipt?.status !== "accepted" || receipt.videoTaskId !== action.taskId || receipt.quoteId !== action.quoteId) throw new Error("invalid confirmation")
        this.clearAction()
        this.update({ receipt, taskId: "", offer: null, quote: null, recovering: "", items: this.state.items.filter(item => item.videoTaskId !== action.taskId) })
      }, error => this.submitError(action, error))
    }
  }

  private submitError(action: Action, error: unknown) {
    if (this.denyAccess(error)) return
    const code = error instanceof AuthError ? error.code : ""
    if (action.kind === "confirmation" && code === "MEMBER_FEE_LIMIT") {
      if (this.clearAction()) this.update({ recovering: "", error: recoveryMessage(error) })
      return
    }
    if (code === "QUOTE_EXPIRED" || code === "CONFLICT") {
      if (this.clearAction()) this.update({ offer: null, quote: null, recovering: "", error: recoveryMessage(error) })
      return
    }
    this.update({ recovering: action.kind, quote: null, error: code ? recoveryMessage(error) : "结果待核对。请用原操作重试。" })
  }

  private denyAccess(error: unknown, quiet = false) {
    if (!creativeAccessLost(error)) return false
    const message = quiet ? "" : recoveryMessage(error)
    // A demoted confirmer may still retrieve their exact committed receipt.
    const canReplayConfirmation = this.action?.kind === "confirmation"
    if (this.action && !canReplayConfirmation) this.clearAction()
    this.update({
      items: [], nextCursor: null, taskId: "", offer: null, quote: null, receipt: null,
      recovering: canReplayConfirmation ? "confirmation" : "",
      error: this.state.recoveryBlocked ? recoveryError : message,
    })
    return true
  }
}
