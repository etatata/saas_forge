import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type MerchantCreditUsage = components["schemas"]["MerchantCreditUsage"]

export async function readMerchantCreditUsage(workspaceId: string, query: URLSearchParams, signal?: AbortSignal) {
  const path = `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/billing/usage?${query}`
  return await siteJSON("merchant", path, "GET", undefined, {}, signal) as MerchantCreditUsage
}
