import { profileAPI, type Page, type ProfileProject } from './profiles.ts'
import { creativeAccessLost, creativeError } from './creative-errors.ts'

export type ProjectListState = {
  items: ProfileProject[]; nextCursor: string | null; query: string
  loading: boolean; loaded: boolean; stale: boolean; denied: boolean; error: string
}
export class ProjectListStore {
  private wid: string
  private read: typeof profileAPI.projects
  private request?: AbortController
  private listeners = new Set<() => void>()
  private state: ProjectListState = { items: [], nextCursor: null, query: '', loading: true, loaded: false, stale: false, denied: false, error: '' }
  constructor(wid: string, read: (wid: string, cursor: string, signal: AbortSignal) => Promise<Page<ProfileProject>> = profileAPI.projects) { this.wid = wid; this.read = read }
  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => this.listeners.delete(listener) }
  private update(patch: Partial<ProjectListState>) { this.state = { ...this.state, ...patch }; this.listeners.forEach(listener => listener()) }
  search(query: string) { this.update({ query }) }
  async load(more = false) {
    if (more && (this.state.loading || !this.state.nextCursor || this.state.stale)) return
    this.request?.abort()
    const request = new AbortController(); this.request = request
    this.update({ loading: true, error: '' })
    try {
      const page = await this.read(this.wid, more ? this.state.nextCursor ?? '' : '', request.signal)
      if (request.signal.aborted) return
      const items = more ? Array.from(new Map([...this.state.items, ...page.items].map(item => [item.id, item])).values()) : page.items
      this.update({ items, nextCursor: page.nextCursor, loaded: true, stale: false, denied: false })
    } catch (error) {
      if (request.signal.aborted) return
      const denied = creativeAccessLost(error)
      this.update({ error: creativeError(error, '项目列表', '读取'), stale: this.state.loaded && !denied,
        ...(denied ? { items: [], nextCursor: null, query: '', loaded: false, denied: true } : {}) })
    } finally { if (!request.signal.aborted) this.update({ loading: false }) }
  }
  dispose() { this.request?.abort(); this.listeners.clear() }
}
