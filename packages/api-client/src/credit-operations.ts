import { AuthError, siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

type S = components["schemas"]
export type CreditInput = S["OperationalCreditInput"]
export type CreditReceipt = S["OperationalCreditReceipt"]
export type CreditPage = S["OperationalCreditPage"]
export type CreditSourcePage = S["OperationalCreditSourcePage"]
export type CreditDraft = Omit<CreditInput, "credits" | "sourceLotId"> & { amount: string; direction: "credit" | "debit"; sourceLotId: string }

// A later rejected retry says nothing about an earlier lost response. Keep that
// uncertainty until the original receipt is recovered; never suggest a new key.
export function creditFailureRecovery(wasUncertain: boolean, error: unknown) {
  const knownRejection = error instanceof AuthError && ["INVALID_INPUT", "NOT_FOUND", "FORBIDDEN", "REAUTHENTICATION_REQUIRED", "CREDIT_SOURCE_UNAVAILABLE", "INSUFFICIENT_CREDITS", "CONFLICT", "CSRF_REJECTED", "ORIGIN_REJECTED"].includes(error.code)
  const uncertain = wasUncertain || !knownRejection
  return { uncertain, canEdit: !uncertain }
}

export function buildCreditInput(draft: CreditDraft): CreditInput {
  if (!/^[1-9][0-9]{0,18}$/.test(draft.amount) || BigInt(draft.amount) > BigInt("9223372036854775807")) throw new AuthError("INVALID_INPUT")
  if (draft.direction === "debit" && (draft.kind !== "adjustment" || !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(draft.sourceLotId))) throw new AuthError("INVALID_INPUT")
  return { workspaceId: draft.workspaceId, businessRef: draft.businessRef, kind: draft.kind, credits: `${draft.direction === "debit" ? "-" : ""}${draft.amount}`, reason: draft.reason.trim(), evidenceRef: draft.evidenceRef, ...(draft.direction === "debit" ? { sourceLotId: draft.sourceLotId } : {}) }
}
const base = "/api/v1/admin/credit-adjustments"
function query(workspaceId: string, cursor: string | null) {
  const search = new URLSearchParams({ workspaceId, limit: "20" })
  if (cursor) search.set("cursor", cursor)
  return search
}
export const creditOperationsAPI = {
  history: async (workspaceId: string, cursor: string | null, signal?: AbortSignal) => await siteJSON("admin", `${base}?${query(workspaceId, cursor)}`, "GET", undefined, {}, signal) as CreditPage,
  sources: async (workspaceId: string, cursor: string | null, signal?: AbortSignal) => await siteJSON("admin", `${base}/available-sources?${query(workspaceId, cursor)}`, "GET", undefined, {}, signal) as CreditSourcePage,
  adjust: async (input: CreditInput) => await siteJSON("admin", base, "POST", input) as CreditReceipt,
}
