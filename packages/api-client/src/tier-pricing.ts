import type { components } from "./schema.d.ts"
import { AuthError, siteJSON } from "./auth.ts"
type S = components["schemas"]
export type TierRelease = S["TierRelease"]
export type TierDraft = S["TierConfigDraft"]
export type TierModel = S["TierModelDraft"]
export type MarginCheck = S["CatalogMarginCheck"]
export type Verification = S["CatalogVerification"]
export class MarginBlockedError extends AuthError {
  check: MarginCheck
  tierId: string
  constructor(check: MarginCheck, tierId: string) { super("CATALOG_MARGIN_BLOCKED"); this.check = check; this.tierId = tierId }
}
const base = "/api/v1/admin/catalog"
const id = encodeURIComponent
async function request<T>(path: string, method: "GET" | "POST", body?: unknown, signal?: AbortSignal): Promise<T> {
  let details: S["CatalogMarginBlockedError"]["details"] | undefined
  const transport: typeof fetch = async (input, init) => {
    const response = await fetch(input, init)
    if (response.status === 422) { const error = await response.clone().json().catch(() => null); if (error?.code === "CATALOG_MARGIN_BLOCKED") details = error.details }
    return response
  }
  try { return await siteJSON("admin", `${base}${path}`, method, body, {}, signal, transport) as T }
  catch (error) { if (details?.check && error instanceof AuthError && error.code === "CATALOG_MARGIN_BLOCKED") throw new MarginBlockedError(details.check, details.tierId); throw error }
}
export const tierPricingAPI = {
  list: (signal?: AbortSignal) => request<TierRelease[]>("/tiers", "GET", undefined, signal),
  history: (tierId: string, signal?: AbortSignal) => request<TierRelease[]>(`/tiers/${id(tierId)}/releases`, "GET", undefined, signal),
  create: (draft: TierDraft) => request<TierRelease>("/tiers", "POST", { draft } satisfies S["TierCreateInput"]),
  save: (tierId: string, expectedRevision: string, draft: TierDraft) => request<TierRelease>(`/tiers/${id(tierId)}/versions`, "POST", { expectedRevision, draft } satisfies S["TierDraftInput"]),
  publish: (release: TierRelease, exceptionReason = "") => request<TierRelease>(`/tier-releases/${id(release.id)}/publish`, "POST", { expectedRevision: release.revision, exceptionReason } satisfies S["TierPublishInput"]),
  verifications: (capability: string, signal?: AbortSignal) => request<Verification[]>(`/verifications?capability=${id(capability)}`, "GET", undefined, signal),
  recordVerification: (input: S["CatalogVerificationInput"]) => request<Verification>("/verifications", "POST", input),
}
