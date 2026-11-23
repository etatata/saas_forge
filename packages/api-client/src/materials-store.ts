import { AuthError } from "./auth.ts"
import { createMaterialFolder, listMaterialAssets, listMaterialFolders, organizeMaterialAsset, retryMaterialValidation, selectMaterialPurpose, uploadMaterialFile, type MaterialFolder, type MaterialPage, type MaterialUpload } from "./materials.ts"

export interface MaterialsAPI {
  list(wid: string, query: Record<string, string>, signal: AbortSignal): Promise<MaterialPage>
  folders(wid: string, signal: AbortSignal): Promise<MaterialFolder[]>
  organize(wid: string, item: MaterialUpload, folder: string | null, tags: string[], signal: AbortSignal): Promise<MaterialUpload>
  upload(wid: string, file: File, key: string, signal: AbortSignal): Promise<MaterialUpload>
  retry(wid: string, item: MaterialUpload, signal: AbortSignal): Promise<MaterialUpload>
  select(wid: string, id: string, signal: AbortSignal): Promise<MaterialUpload>
  createFolder(wid: string, name: string, key: string, signal: AbortSignal): Promise<MaterialFolder>
}
const materialAPI: MaterialsAPI = {
  list: listMaterialAssets, folders: listMaterialFolders, upload: uploadMaterialFile, retry: retryMaterialValidation,
  organize: (wid, item, folder, tags, signal) => organizeMaterialAsset(wid, item.id, item.organizationRevision, folder, tags, signal),
  select: (wid, id, signal) => selectMaterialPurpose(wid, id, "marketing", signal), createFolder: createMaterialFolder,
}
type Outcome = { id: string; name: string; status: "pending" | "success" | "error"; message: string; file?: File }
type State = { nextCursor: string | null; items: MaterialUpload[]; folders: MaterialFolder[]; selected: string[]; outcomes: Outcome[]; loading: boolean; pending: boolean; error: string }
const message = (error: unknown) => error instanceof Error ? error.message : "操作失败，请重试。"

export class MaterialsStore {
  private wid: string
  private api: MaterialsAPI
  private listeners = new Set<() => void>()
  private state: State = { nextCursor: null, items: [], folders: [], selected: [], outcomes: [], loading: true, pending: false, error: "" }
  private generation = 0
  private request?: AbortController
  private query: Record<string, string> = {}
  constructor(wid: string, api: MaterialsAPI = materialAPI) { this.wid = wid; this.api = api }
  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  private update(patch: Partial<State>) { this.state = { ...this.state, ...patch }; this.listeners.forEach(listener => listener()) }
  private begin(loading = false) {
    this.request?.abort(); this.request = new AbortController()
    const generation = ++this.generation
    this.update({ loading, pending: true, error: "" })
    return { generation, signal: this.request.signal }
  }
  private fail(generation: number, error: unknown) {
    if (generation !== this.generation) return
    if (error instanceof AuthError && ["UNAUTHENTICATED", "NOT_FOUND", "FORBIDDEN"].includes(error.code)) {
      this.update({ nextCursor: null, items: [], folders: [], selected: [], outcomes: [], error: error.message })
    } else this.update({ error: error instanceof AuthError && error.code === "ASSET_VALIDATION_UNAVAILABLE" ? "素材服务尚未配置或暂时不可用，请联系管理员。" : message(error) })
  }
  private finish(generation: number) { if (generation === this.generation) this.update({ loading: false, pending: false }) }
  private async refresh(generation: number, signal: AbortSignal) {
    const [page, folders] = await Promise.all([this.api.list(this.wid, this.query, signal), this.api.folders(this.wid, signal)])
    if (generation !== this.generation) return
    this.update({ nextCursor: page.nextCursor, items: page.items, folders, selected: this.state.selected.filter(id => page.items.some(item => item.id === id)) })
  }
  async load(query: Record<string, string>) {
    this.query = { ...query }
    const { generation, signal } = this.begin(true)
    try { await this.refresh(generation, signal) } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  async loadMore() {
    if (this.state.pending || !this.state.nextCursor) return
    const cursor = this.state.nextCursor
    const { generation, signal } = this.begin()
    try {
      const page = await this.api.list(this.wid, { ...this.query, cursor }, signal)
      if (generation === this.generation) this.update({ items: Array.from(new Map([...this.state.items, ...page.items].map(item => [item.id, item])).values()), nextCursor: page.nextCursor })
    } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  select(id: string) {
    if (this.state.pending) return
    this.update({ selected: this.state.selected.includes(id) ? this.state.selected.filter(value => value !== id) : [...this.state.selected, id] })
  }
  private result(generation: number, id: string, status: Outcome["status"], text: string) {
    if (generation === this.generation) this.update({ outcomes: this.state.outcomes.map(item => item.id === id ? { ...item, status, message: text, file: status === "success" ? undefined : item.file } : item) })
  }
  async upload(files: File[]) {
    if (this.state.pending) return
    const outcomes = files.map(file => ({ id: crypto.randomUUID(), name: file.name, status: "pending" as const, message: "正在上传并验证", file }))
    this.update({ outcomes: [...this.state.outcomes, ...outcomes] })
    await this.send(outcomes)
  }
  private async send(outcomes: Outcome[]) {
    const { generation, signal } = this.begin()
    await Promise.all(outcomes.map(async item => {
      try {
        await this.api.upload(this.wid, item.file!, item.id, signal)
        this.result(generation, item.id, "success", "上传并验证完成")
      } catch (error) {
        this.result(generation, item.id, "error", message(error))
        if (generation === this.generation && error instanceof AuthError && ["UNAUTHENTICATED", "NOT_FOUND", "FORBIDDEN"].includes(error.code)) {
          this.fail(generation, error); this.finish(generation); this.dispose()
        }
      }
    }))
    if (generation !== this.generation) return
    try { await this.refresh(generation, signal) } catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  async retryUpload(id: string) {
    if (this.state.pending) return
    const item = this.state.outcomes.find(item => item.id === id && item.status === "error" && item.file)
    if (!item) return
    this.update({ outcomes: this.state.outcomes.map(value => value.id === id ? { ...value, status: "pending", message: "正在重试原上传" } : value) })
    await this.send([item])
  }
  private async act(items: MaterialUpload[], operation: (item: MaterialUpload, signal: AbortSignal) => Promise<MaterialUpload>) {
    if (this.state.pending || !items.length) return
    const { generation, signal } = this.begin()
    const outcomes: Outcome[] = items.map(item => ({ id: crypto.randomUUID(), name: item.name, status: "pending", message: "处理中" }))
    this.update({ outcomes: [...this.state.outcomes, ...outcomes] })
    let denied = false
    await Promise.all(items.map(async (item, index) => {
      try { await operation(item, signal); this.result(generation, outcomes[index].id, "success", "操作完成") }
      catch (error) {
        this.result(generation, outcomes[index].id, "error", message(error))
        this.fail(generation, error)
        if (error instanceof AuthError && ["UNAUTHENTICATED", "NOT_FOUND", "FORBIDDEN"].includes(error.code)) denied = true
      }
    }))
    if (generation !== this.generation) return
    try { if (!denied) await this.refresh(generation, signal) } catch (error) { this.fail(generation, error) }
    finally { if (generation === this.generation) this.update({ selected: [] }); this.finish(generation) }
  }
  private selected() { return this.state.items.filter(item => this.state.selected.includes(item.id)) }
  async organize(folder: string | null | undefined, tags: string[]) { await this.act(this.selected(), (item, signal) => this.api.organize(this.wid, item, folder === undefined ? item.folderId : folder, tags, signal)) }
  async useSelected() {
    const items = this.selected()
    if (items.some(item => item.state !== "ready")) { this.update({ error: "请仅选择已就绪素材。" }); return }
    await this.act(items, (item, signal) => this.api.select(this.wid, item.id, signal))
  }
  async retry(item: MaterialUpload) { await this.act([item], (item, signal) => this.api.retry(this.wid, item, signal)) }
  async createFolder(name: string) {
    if (this.state.pending) return
    const { generation, signal } = this.begin()
    try { await this.api.createFolder(this.wid, name, crypto.randomUUID(), signal); await this.refresh(generation, signal) }
    catch (error) { this.fail(generation, error) }
    finally { this.finish(generation) }
  }
  dispose() { this.request?.abort(); this.generation++ }
}
