import { creativeInputAPI } from "./creative-inputs.ts"
import { AuthError } from "./auth.ts"
import type { components } from "./schema.d.ts"
import { preferenceMatrix } from "./creative-preferences.ts"

type Support = components["schemas"]["CreativePreferenceSupport"]
export type ProductionProfile = components["schemas"]["ProductionProfile"]
export type PreferenceSupportState = { productionProfiles?: readonly ProductionProfile[]; loading: boolean; error: string; support: Support | null; skillName: string; versionChanged: boolean; accessLost?: boolean }

export class PreferenceSupportStore {
  private workspaceId: string
  private versionId: string | null
  private request?: AbortController
  private generation = 0
  private baselineDigest?: string
  private listeners = new Set<() => void>()
  private state: PreferenceSupportState = { loading: false, error: "", support: null, skillName: "", versionChanged: false }
  constructor(workspaceId: string, versionId: string | null) { this.workspaceId = workspaceId; this.versionId = versionId }
  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  private update(patch: Partial<PreferenceSupportState>) { this.state = { ...this.state, ...patch }; this.listeners.forEach(listener => listener()) }
  start(reviewedDigest?: string) { this.baselineDigest = reviewedDigest; return this.load() }
  async load() {
    this.request?.abort()
    const request = new AbortController()
    this.request = request
    const generation = ++this.generation
    this.update({ loading: true, error: "", support: null, productionProfiles: undefined, versionChanged: false, accessLost: false })
    try {
      const page = await creativeInputAPI.skills(this.workspaceId, request.signal, this.versionId)
      if (request.signal.aborted || generation !== this.generation) return
      const skill = this.versionId ? page.items.find(item => item.versionId === this.versionId) : page.items.find(item => item.code === "marketing_video")
      const support = skill?.preferenceSupport
      if (!skill?.available || !support || support.skillVersionId !== skill.versionId || (support.status === "supported" && !preferenceMatrix(support))) {
        this.update({ loading: false, error: "当前技能版本的支持配置不可用，请重试或重新选择技能。", skillName: skill?.name ?? "", support: null })
        return
      }
      if (this.baselineDigest === undefined && support.digest) this.baselineDigest = support.digest
      this.update({ loading: false, support, productionProfiles: skill.productionProfiles ?? [], skillName: skill.name, versionChanged: Boolean(support.digest && this.baselineDigest && support.digest !== this.baselineDigest) })
    } catch (error) {
      if (!request.signal.aborted && generation === this.generation) {
        const accessLost = error instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
        this.update({ loading: false, error: accessLost ? "访问权限已变化，请返回工作空间重新核对。" : "支持配置读取失败，已保留候选，请重试。", support: null, skillName: accessLost ? "" : this.state.skillName, accessLost })
      }
    }
  }
  acknowledgeVersion() {
    if (!this.state.support?.digest || !preferenceMatrix(this.state.support)) return
    this.baselineDigest = this.state.support.digest
    this.update({ versionChanged: false })
  }
  dispose() {
    this.generation++
    this.request?.abort()
    this.state = { loading: false, error: "", support: null, skillName: "", versionChanged: false }
    this.listeners.clear()
  }
}
