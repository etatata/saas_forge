import { AuthError } from "./auth.ts"
import type { Workspace, WorkspaceAPI } from "./workspaces.ts"

export type DefaultWorkspaceState = {
  userId: string
  status: "idle" | "loading" | "ready" | "error"
  workspace: Workspace | null
}
export const emptyDefaultWorkspace: DefaultWorkspaceState = { userId: "", status: "idle", workspace: null }

type Request = { controller: AbortController; result: Promise<Workspace> }
export class DefaultWorkspaceStore {
  private api: Pick<WorkspaceAPI, "ensure" | "setDefault">
  private state = emptyDefaultWorkspace
  private listeners = new Set<() => void>()
  private read?: Request
  private write?: AbortController

  constructor(api: Pick<WorkspaceAPI, "ensure" | "setDefault">) { this.api = api }
  snapshot = () => this.state
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  private publish(state: DefaultWorkspaceState) { this.state = state; this.listeners.forEach(fn => fn()) }

  clear = () => {
    this.read?.controller.abort()
    this.write?.abort()
    this.read = undefined
    this.write = undefined
    this.publish(emptyDefaultWorkspace)
  }

  resolve(userId: string): Promise<Workspace> {
    if (!userId) return Promise.reject(new AuthError("UNAUTHENTICATED"))
    if (userId !== this.state.userId) this.clear()
    if (this.state.workspace) return Promise.resolve(this.state.workspace)
    if (this.read) return this.read.result
    const controller = new AbortController()
    const result = this.api.ensure(controller.signal).then(workspace => {
      controller.signal.throwIfAborted()
      this.publish({ userId, status: "ready", workspace })
      return workspace
    }).catch(reason => {
      controller.signal.throwIfAborted()
      this.publish({ userId, status: "error", workspace: null })
      throw reason
    }).finally(() => { if (this.read?.controller === controller) this.read = undefined })
    this.read = { controller, result }
    this.publish({ userId, status: "loading", workspace: null })
    return result
  }

  setDefault = async (id: string, signal?: AbortSignal): Promise<Workspace> => {
    const { userId } = this.state
    if (!userId) throw new AuthError("UNAUTHENTICATED")
    if (this.write) throw new AuthError("CONFLICT")
    const controller = new AbortController()
    const active = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal
    this.write = controller
    try {
      active.throwIfAborted()
      const workspace = await this.api.setDefault(id, active)
      active.throwIfAborted()
      this.read?.controller.abort()
      this.read = undefined
      this.publish({ userId, status: "ready", workspace })
      return workspace
    } finally { if (this.write === controller) this.write = undefined }
  }
}
