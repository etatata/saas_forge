import { creativeAccessLost, creativeError, notifyCreativeSessionLoss } from './creative-errors.ts'
import { AuthError } from "./auth.ts"
import { marketingRequestStatusLabels, submitMarketingRequest, type MarketingRequestInput, type MarketingRequestReceipt } from "./marketing-requests.ts"
import { profileAPI, type Page, type ProfileProject } from "./profiles.ts"
import { recoveryError, recoveryToken, type ActionRecovery } from "./action-recovery.ts"

export type MarketingRequestPort = {
  projects(workspaceId: string, cursor: string, signal: AbortSignal): Promise<Page<ProfileProject>>
  submit(workspaceId: string, projectId: string, input: MarketingRequestInput, key: string, signal?: AbortSignal): Promise<MarketingRequestReceipt>
}

export type MarketingRequestState = {
  projects: ProfileProject[]
  nextCursor: string | null
  projectId: string
  loading: boolean
  projectError: string
  submitting: boolean
  recovering: boolean
  sourceRevision: string | null
  sourceLicenseRegion: string | null
  error: string
  receipt: MarketingRequestReceipt | null
  recoveryBlocked: boolean
  denied: boolean
}

const rejected = new Set(["INVALID_INPUT", "CONFLICT", "FORBIDDEN", "NOT_FOUND", "WORKSPACE_RESTRICTED", "UNAUTHENTICATED", "EMAIL_VERIFICATION_REQUIRED", "CSRF_REJECTED"])
const initialState = (): MarketingRequestState => ({ projects: [], nextCursor: null, projectId: "", loading: false, projectError: "", submitting: false, recovering: false, sourceRevision: null, sourceLicenseRegion: null, error: "", receipt: null, recoveryBlocked: false, denied: false })

function validReceipt(value: unknown, workspaceId: string, projectId: string, licenseRegion: string | undefined): value is MarketingRequestReceipt {
  if (!value || typeof value !== "object") return false
  const receipt = value as Partial<MarketingRequestReceipt>
  return receipt.licenseRegion === licenseRegion && receipt.workspaceId === workspaceId && receipt.projectRef === projectId && receipt.kind === "single"
    && typeof receipt.requestId === "string" && receipt.requestId.length > 0
    && typeof receipt.videoTaskId === "string" && receipt.videoTaskId.length > 0
    && typeof receipt.projectRevision === "string" && /^(0|[1-9][0-9]*)$/.test(receipt.projectRevision)
    && typeof receipt.status === "string" && Object.hasOwn(marketingRequestStatusLabels, receipt.status)
    && typeof receipt.createdAt === "string" && Number.isFinite(Date.parse(receipt.createdAt))
}

export class MarketingRequestStore {
  private workspaceId: string
  private port: MarketingRequestPort
  private state: MarketingRequestState = initialState()
  private listeners = new Set<() => void>()
  private projectRequest?: AbortController
  private submissionRequest?: AbortController
  private pending?: { projectId: string; input: MarketingRequestInput; key: string; uncertain: boolean }
  private disposed = false
  private recovery?: ActionRecovery
  private recoveryFactory?: () => ActionRecovery
  private restored = false

  constructor(workspaceId: string, port: MarketingRequestPort = { projects: profileAPI.projects, submit: submitMarketingRequest }, recovery?: () => ActionRecovery) {
    this.workspaceId = workspaceId
    this.port = port
    this.recoveryFactory = recovery
  }

  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => this.listeners.delete(listener) }

  private update(patch: Partial<MarketingRequestState>) {
    if (this.disposed) return
    this.state = { ...this.state, ...patch }
    this.listeners.forEach(listener => listener())
  }

  private restore() {
    if (this.restored) return !this.state.recoveryBlocked
    this.restored = true
    try {
      this.recovery = this.recoveryFactory?.()
      if (!this.recovery) return true
      if (this.recovery.workspaceId !== this.workspaceId) throw new Error(recoveryError)
      const saved = this.recovery.read()
      if (saved !== null) {
        const value = saved as { kind: string; projectId: string; input: MarketingRequestInput; key: string }
        if (!value || value.kind !== "request" || !recoveryToken(value.projectId) || !recoveryToken(value.key) || !value.input || !recoveryToken(value.input.draftId) || typeof value.input.revision !== "string" || !/^(0|[1-9][0-9]*)$/.test(value.input.revision) || typeof value.input.licenseRegion !== "string" || !/^[A-Z]{2}$/.test(value.input.licenseRegion)) throw new Error(recoveryError)
        this.pending = { projectId: value.projectId, key: value.key, input: { draftId: value.input.draftId, revision: value.input.revision, licenseRegion: value.input.licenseRegion }, uncertain: true }
        this.update({ projectId: value.projectId, recovering: true, sourceRevision: value.input.revision, sourceLicenseRegion: value.input.licenseRegion ?? null })
      }
      return true
    } catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
  }

  private remember() {
    try {
      if (this.pending) {
        const { projectId, input, key } = this.pending
        this.recovery?.write({ kind: "request", projectId, input, key })
      }
      return true
    } catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
  }

  private forget() {
    try { this.recovery?.clear(); return true }
    catch { this.update({ recoveryBlocked: true, error: recoveryError }); return false }
  }

  async loadProjects(more = false) {
    if (more && (this.state.loading || !this.state.nextCursor)) return
    this.disposed = false
    if (!this.restore()) return
    this.projectRequest?.abort()
    const request = new AbortController()
    this.projectRequest = request
    const cursor = more ? this.state.nextCursor ?? "" : ""
    this.update({ loading: true, projectError: "" })
    try {
      const page = await this.port.projects(this.workspaceId, cursor, request.signal)
      if (request.signal.aborted || this.disposed) return
      const projects = Array.from(new Map([...(more ? this.state.projects : []), ...page.items].map(item => [item.id, item])).values())
      const projectId = this.pending || this.state.receipt || projects.some(item => item.id === this.state.projectId) ? this.state.projectId : ""
      this.update({ projects, projectId, nextCursor: page.nextCursor, denied: false })
    } catch (error) {
      if (request.signal.aborted) return
      if (creativeAccessLost(error)) { this.invalidate(); this.update({ projectError: creativeError(error, "项目列表", "读取") }); return }
      this.update({ projectError: creativeError(error, "项目列表", "读取"), ...(creativeAccessLost(error) ? { projects: [], projectId: "", nextCursor: null } : {}) })
    } finally {
      if (!request.signal.aborted) this.update({ loading: false })
    }
  }

  invalidate() {
    this.disposed = false
    this.restore()
    this.projectRequest?.abort(); this.submissionRequest?.abort()
    this.pending = undefined
    const cleared = this.forget()
    this.update({ ...initialState(), denied: true, recoveryBlocked: !cleared, error: cleared ? '原操作上下文已清理，请重新核对当前访问权限。' : recoveryError })
  }
  selectProject(projectId: string) {
    if (this.pending || this.state.submitting || this.state.receipt || this.disposed) return
    if (projectId && !this.state.projects.some(item => item.id === projectId)) return
    this.update({ projectId, error: "" })
  }

  newRequest() {
    if (this.pending || this.state.submitting || this.disposed || this.state.recoveryBlocked || !this.forget()) return
    this.update({ receipt: null, sourceRevision: null, sourceLicenseRegion: null, recovering: false, error: "" })
  }

  async send(input: MarketingRequestInput | null) {
    if (this.disposed || this.state.denied || this.state.submitting || this.state.receipt || !this.restore()) return
    if (!this.pending) {
      if (this.state.loading || this.state.projectError) return
      if (!input || !input.licenseRegion || !/^[A-Z]{2}$/.test(input.licenseRegion) || !this.state.projectId || !this.state.projects.some(item => item.id === this.state.projectId)) return
      this.pending = { projectId: this.state.projectId, input: { draftId: input.draftId, revision: input.revision, licenseRegion: input.licenseRegion }, key: crypto.randomUUID(), uncertain: false }
    }
    const pending = this.pending
    if (!this.remember()) return
    const request = new AbortController()
    this.submissionRequest = request
    this.update({ submitting: true, recovering: false, error: "", sourceRevision: pending.input.revision, sourceLicenseRegion: pending.input.licenseRegion ?? null })
    try {
      const receipt = await this.port.submit(this.workspaceId, pending.projectId, pending.input, pending.key, request.signal)
      if (request.signal.aborted || this.disposed) return
      if (!validReceipt(receipt, this.workspaceId, pending.projectId, pending.input.licenseRegion)) throw new Error("invalid marketing request receipt")
      this.pending = undefined
      this.update({ receipt, error: "", recovering: false })
    } catch (error) {
      if (request.signal.aborted || this.disposed) return
      if(error instanceof AuthError && ['FORBIDDEN','NOT_FOUND'].includes(error.code)){this.invalidate();return}
      notifyCreativeSessionLoss(error)
      const authoritativeRejection = !pending.uncertain && error instanceof AuthError && rejected.has(error.code)
      if (authoritativeRejection) { if (!this.forget()) return; this.pending = undefined }
      else pending.uncertain = true
      this.update({ recovering: !authoritativeRejection, error: authoritativeRejection ? "请求未通过受理检查，请核对项目、输入和权限后再操作。" : "发送结果暂时未知。请按原请求重试以恢复回执，当前编辑仍保留。" })
    } finally {
      if (!request.signal.aborted) this.update({ submitting: false })
    }
  }

  dispose() {
    this.disposed = true
    this.projectRequest?.abort()
    this.submissionRequest?.abort()
    this.pending = undefined
    this.recovery = undefined
    this.restored = false
    this.state = initialState()
    this.listeners.clear()
  }
}
