import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

type Schemas = components["schemas"]
export type TaskInputSupplement = Schemas["TaskInputSupplement"]
export type TaskInputSupplementList = Schemas["TaskInputSupplementList"]
export type RequestTaskInput = Schemas["RequestTaskInput"]
export type SubmitTaskInput = Schemas["SubmitTaskInput"]
export type ReviewTaskInput = Schemas["ReviewTaskInput"]

function projectPath(workspace: string, project: string) {
  return `/workspaces/${encodeURIComponent(workspace)}/projects/${encodeURIComponent(project)}`
}

function taskPath(workspace: string, project: string, task: string) {
  return `${projectPath(workspace, project)}/marketing-requests/${encodeURIComponent(task)}/input-supplement`
}

export const taskInputSupplements = {
  list: async (workspace: string, project: string, signal?: AbortSignal) =>
    await siteJSON("merchant", `/api/v1${projectPath(workspace, project)}/input-supplements`, "GET", undefined, {}, signal) as TaskInputSupplementList,
  submit: async (workspace: string, project: string, task: string, input: SubmitTaskInput) =>
    await siteJSON("merchant", `/api/v1${taskPath(workspace, project, task)}`, "POST", input) as Schemas["TaskInputAction"],
}

export const adminTaskInputSupplements = {
  read: async (workspace: string, project: string, task: string, signal?: AbortSignal) =>
    await siteJSON("admin", `/api/v1/admin${taskPath(workspace, project, task)}`, "GET", undefined, {}, signal) as TaskInputSupplement,
  request: async (workspace: string, project: string, task: string, input: RequestTaskInput) =>
    await siteJSON("admin", `/api/v1/admin${taskPath(workspace, project, task)}`, "POST", input) as Schemas["TaskInputAction"],
  review: async (workspace: string, project: string, task: string, input: ReviewTaskInput) =>
    await siteJSON("admin", `/api/v1/admin${taskPath(workspace, project, task)}/review`, "POST", input) as Schemas["TaskInputAction"],
}
