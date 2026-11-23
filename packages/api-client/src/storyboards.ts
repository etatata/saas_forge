import { siteJSON } from "./auth.ts"

export type Storyboard = { id: string; workspaceId: string; projectRef: string; revision: number; confirmed: boolean; content: Record<string, unknown> }
const root = (wid: string, project: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}/projects/${encodeURIComponent(project)}/storyboard`

export const storyboardAPI = {
  get: async (wid: string, project: string, signal?: AbortSignal) => await siteJSON("merchant", root(wid, project), "GET", undefined, {}, signal) as Storyboard,
  save: async (wid: string, project: string, input: { expectedRevision: string; content: Record<string, unknown> }, signal?: AbortSignal) => await siteJSON("merchant", root(wid, project), "PUT", input, {}, signal) as Storyboard,
  confirm: async (wid: string, project: string, storyboardId: string, signal?: AbortSignal) => { await siteJSON("merchant", `${root(wid, project)}/${encodeURIComponent(storyboardId)}/confirm`, "POST", {}, {}, signal) },
  fork: async (wid: string, project: string, storyboardId: string, input: { expectedRevision: string; content: Record<string, unknown> }, signal?: AbortSignal) => await siteJSON("merchant", `${root(wid, project)}/${encodeURIComponent(storyboardId)}/revisions`, "POST", input, {}, signal) as Storyboard,
}
