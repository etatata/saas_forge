import { AuthError } from "./auth.ts"
import type { Workspace, WorkspaceAPI } from "./workspaces.ts"
export interface WorkspaceState {
  authRequired: boolean
  current: Workspace | null
  draft: string
  spaces: Workspace[]
  target: string | null
  error: string
  notice: string
  pending: boolean
  nextCursor: string | null
}
const combine = (items: Workspace[]) => Array.from(new Map(items.map(w => [w.id, w])).values())
const errorMessage = (error: unknown) => error instanceof AuthError ? error.message : "连接失败，原空间和输入已保留，请重试。"
function validName(name: string) { return Array.from(name.trim()).length >= 1 && Array.from(name.trim()).length <= 80 && !/[\u0000-\u001f\u007f-\u009f]/u.test(name.trim()) }

export class WorkspaceStore {
  private api: WorkspaceAPI
  private navigate?: (id: string, replace?: boolean) => void
  private listeners = new Set<() => void>()
  private state: WorkspaceState = { authRequired: false, current: null, draft: "", spaces: [], target: null, error: "", notice: "", pending: false, nextCursor: null }
  private generation = 0
  private request?: AbortController
  private createIntent: { name: string, key: string } | null = null
  constructor(api: WorkspaceAPI, navigate?: (id: string, replace?: boolean) => void) { this.api = api; this.navigate = navigate }
  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  private update(patch: Partial<WorkspaceState>) { this.state = { ...this.state, ...patch }; this.listeners.forEach(listener => listener()) }
  private begin() {
    this.request?.abort(); this.request = new AbortController()
    const generation = ++this.generation
    this.update({ pending: true, error: "", notice: "" })
    return { generation, signal: this.request.signal }
  }
  private fail(generation: number, error: unknown, currentRead = false) {
    if (generation === this.generation) {
      if (error instanceof AuthError && error.code === "UNAUTHENTICATED") this.update({ authRequired: true, current: null, draft: "", spaces: [], target: null, nextCursor: null, error: "请先登录受邀账号。" })
      else if (currentRead && error instanceof AuthError && (error.code === "NOT_FOUND" || error.code === "FORBIDDEN")) this.update({ current: null, draft: "", spaces: [], target: null, nextCursor: null, error: error.message })
      else this.update({ error: errorMessage(error) })
    }
  }
  private finish(generation: number) { if (generation === this.generation) this.update({ pending: false }) }
  private commit(workspace: Workspace, notice = "") {
    this.update({ current: workspace, draft: workspace.name, spaces: combine([...this.state.spaces, workspace]), target: null, notice })
  }
  isDirty = () => !!this.state.current && this.state.draft !== this.state.current.name
  async start(id?: string) {
    const { generation, signal } = this.begin()
    try {
      const [current, page] = await Promise.all([id ? this.api.get(id, signal) : this.api.ensure(signal), this.api.list(null, signal)])
      if (generation !== this.generation) return
      this.update({ spaces: combine([current, ...page.items]), nextCursor: page.pageInfo.nextCursor })
      this.commit(current)
      if (!id) this.navigate?.(current.id, true)
    } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  edit(name: string) { if (!this.state.pending) this.update({ draft: name }) }
  async requestSwitch(id: string) {
    if (this.state.pending || id === this.state.current?.id) return
    this.update({ target: id, error: "", notice: "" })
    if (!this.isDirty()) await this.resolveSwitch("discard")
  }
  private async persist(generation: number, signal: AbortSignal) {
    const { current, draft } = this.state
    if (!current || !validName(draft)) throw new AuthError("INVALID_INPUT")
    const saved = await this.api.rename(current.id, draft, current.revision, signal)
    if (generation === this.generation) this.update({ current: saved, draft: saved.name, spaces: combine([...this.state.spaces, saved]) })
  }
  async resolveSwitch(choice: "cancel" | "discard" | "save") {
    if (this.state.pending) return
    if (choice === "cancel") { this.update({ target: null, error: "" }); return }
    const target = this.state.target
    if (!target) return
    const { generation, signal } = this.begin()
    try {
      if (choice === "save") await this.persist(generation, signal)
      if (generation !== this.generation) return
      const next = await this.api.setDefault(target, signal)
      if (generation !== this.generation) return
      this.commit(next); this.navigate?.(next.id)
    } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  async save() {
    if (this.state.pending) return
    const { generation, signal } = this.begin()
    try { await this.persist(generation, signal); if (generation === this.generation) this.update({ notice: "空间名称已保存。" }) }
    catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  async refresh() {
    if (this.state.pending || !this.state.current) return
    const id = this.state.current.id, dirty = this.isDirty()
    const { generation, signal } = this.begin()
    try {
      const current = await this.api.get(id, signal)
      if (generation !== this.generation) return
      this.update({ current, draft: dirty ? this.state.draft : current.name, spaces: combine([...this.state.spaces, current]), notice: dirty ? "已读取最新信息并保留本地输入，请核对后再保存。" : "空间信息已刷新。" })
    } catch (error) { this.fail(generation, error, true) }
    finally { this.finish(generation) }
  }
  async loadMore() {
    if (this.state.pending || !this.state.nextCursor) return
    const cursor = this.state.nextCursor
    const { generation, signal } = this.begin()
    try {
      const page = await this.api.list(cursor, signal)
      if (generation === this.generation) this.update({ spaces: combine([...this.state.spaces, ...page.items]), nextCursor: page.pageInfo.nextCursor })
    } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  async create(name: string) {
    if (this.state.pending) return false
    if (!validName(name)) { this.update({ error: "名称去首尾空白后须为 1–80 字，不能包含控制字符。" }); return false }
    name = name.trim()
    if (this.createIntent?.name !== name) this.createIntent = { name, key: crypto.randomUUID() }
    const intent = this.createIntent
    const { generation, signal } = this.begin()
    try {
      const receipt = await this.api.create(name, intent.key, signal)
      if (generation !== this.generation) return false
      const workspace = this.isDirty() ? await this.api.get(receipt.workspaceId, signal) : await this.api.setDefault(receipt.workspaceId, signal)
      if (generation !== this.generation) return false
      this.createIntent = null
      if (this.isDirty()) this.update({ spaces: combine([...this.state.spaces, workspace]), target: workspace.id, notice: "空间已创建，请先处理当前未保存修改再切换。" })
      else { this.commit(workspace, "空间已创建。"); this.navigate?.(workspace.id) }
      return true
    } catch (error) { this.fail(generation, error); return false }
    finally { this.finish(generation) }
  }
  dispose() { this.generation++; this.request?.abort() }
}
