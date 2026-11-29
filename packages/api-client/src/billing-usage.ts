import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type UserCreditUsage = components["schemas"]["UserCreditUsage"]

export async function readUserCreditUsage(workspaceId: string, query: URLSearchParams, signal?: AbortSignal) {
  const path = `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/billing/usage?${query}`
  return await siteJSON("user", path, "GET", undefined, {}, signal) as UserCreditUsage
}
