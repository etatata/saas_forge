import { siteJSON } from "./auth.ts"
import type { operations } from "./schema.d.ts"

type Read = operations["getAdminDAGRecoveryOffer"]
type Submit = operations["submitAdminDAGRecovery"]
type Target = Read["parameters"]["path"]
export type AdminDAGRecoveryOffer = NonNullable<Read["responses"][200]["content"]["application/json"]["offer"]>
export type AdminDAGRecoveryReceipt = Submit["responses"][200]["content"]["application/json"]

function path({ workspaceId, projectId, taskId }: Target): string {
  return `/api/v1/admin/workspaces/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}/tasks/${encodeURIComponent(taskId)}/dag-recovery`
}

export const adminDAGRecovery = {
  async read(target: Target, signal: AbortSignal) {
    return await siteJSON("admin", path(target), "GET", undefined, {}, signal) as Read["responses"][200]["content"]["application/json"]
  },
  async submit(target: Target, command: Submit["requestBody"]["content"]["application/json"]) {
    return await siteJSON("admin", path(target), "POST", command) as AdminDAGRecoveryReceipt
  },
}
