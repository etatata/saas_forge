import type { components } from "./schema.d.ts"
import { siteJSON } from "./auth.ts"
export type Workspace = components["schemas"]["Workspace"]
export type WorkspacePage = components["schemas"]["WorkspacePage"]
export type WorkspaceCreation = components["schemas"]["WorkspaceCreation"]
export interface WorkspaceAPI {
  setDefault(id: string, signal: AbortSignal): Promise<Workspace>
  ensure(signal: AbortSignal): Promise<Workspace>
  list(cursor: string | null, signal: AbortSignal): Promise<WorkspacePage>
  get(id: string, signal: AbortSignal): Promise<Workspace>
  create(name: string, key: string, signal: AbortSignal): Promise<WorkspaceCreation>
  rename(id: string, name: string, revision: string, signal: AbortSignal): Promise<Workspace>
}
export const workspaceAPI: WorkspaceAPI = {
  async setDefault(workspaceId, signal) { return await siteJSON("user", "/api/v1/workspaces/default", "POST", { workspaceId } satisfies components["schemas"]["DefaultWorkspaceInput"], {}, signal) as Workspace },
  async ensure(signal) { return await siteJSON("user", "/api/v1/workspaces/ensure", "POST", undefined, {}, signal) as Workspace },
  async list(cursor, signal) { return await siteJSON("user", `/api/v1/workspaces?limit=20${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`, "GET", undefined, {}, signal) as WorkspacePage },
  async get(id, signal) { return await siteJSON("user", `/api/v1/workspaces/${encodeURIComponent(id)}`, "GET", undefined, {}, signal) as Workspace },
  async create(name, key, signal) { return await siteJSON("user", "/api/v1/workspaces", "POST", { name } satisfies components["schemas"]["WorkspaceNameInput"], { "Idempotency-Key": key }, signal) as WorkspaceCreation },
  async rename(id, name, expectedRevision, signal) { return await siteJSON("user", `/api/v1/workspaces/${encodeURIComponent(id)}`, "PATCH", { name, expectedRevision } satisfies components["schemas"]["WorkspaceRenameInput"], {}, signal) as Workspace },
}
