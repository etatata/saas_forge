import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"
export type MarketingQuoteSummary = components["schemas"]["MarketingQuoteSummary"]
export type MarketingTotalQuote = components["schemas"]["MarketingTotalQuote"]
export type MarketingQuoteReceipt = components["schemas"]["MarketingQuoteConfirmationReceipt"]
export type MarketingStagePreview = components["schemas"]["MarketingStagePreview"]
export type MarketingTaskStatus = components["schemas"]["MarketingTaskStatus"]
export type MarketingRegenerationInput = components["schemas"]["MarketingRegenerationInput"]
export type MarketingRegenerationQuote = components["schemas"]["MarketingRegenerationQuote"]
type MarketingRegenerationReceipt = components["schemas"]["MarketingRegenerationReceipt"]
const base = (w: string, p: string, t: string) => `/api/v1/workspaces/${encodeURIComponent(w)}/projects/${encodeURIComponent(p)}/marketing-requests/${encodeURIComponent(t)}`
export async function readMarketingTaskStatus(w: string, p: string, t: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${base(w, p, t)}/status`, "GET", undefined, {}, signal) as MarketingTaskStatus
}
export async function readMarketingStagePreview(w: string, p: string, t: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${base(w, p, t)}/stage-preview`, "GET", undefined, {}, signal) as MarketingStagePreview
}
export async function regenerateMarketingPreview(w: string, p: string, t: string, input: MarketingRegenerationInput, key: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${base(w, p, t)}/stage-preview/regenerations`, "POST", input, { "Idempotency-Key": key }, signal) as MarketingRegenerationReceipt
}
export async function quoteMarketingPreviewRegeneration(w: string, p: string, t: string, input: MarketingRegenerationInput, key: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${base(w, p, t)}/stage-preview/regeneration-quotes`, "POST", input, { "Idempotency-Key": key }, signal) as MarketingRegenerationQuote
}
export async function confirmMarketingPreviewRegeneration(w: string, p: string, t: string, quoteId: string, key: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${base(w, p, t)}/stage-preview/regeneration-quotes/${encodeURIComponent(quoteId)}/confirm`, "POST", {}, { "Idempotency-Key": key }, signal) as MarketingRegenerationReceipt
}
export function marketingPreviewKeyframeUrl(w: string, p: string, t: string, output: string) {
  return `${base(w, p, t)}/stage-preview/keyframes/${encodeURIComponent(output)}`
}
export const marketingQuotes = {
 summary: async (w: string, p: string, t: string, signal?: AbortSignal) => await siteJSON("merchant", `${base(w, p, t)}/quote-summary`, "GET", undefined, {}, signal) as MarketingQuoteSummary,
 create: async (w: string, p: string, t: string, digest: string, key: string, signal?: AbortSignal) => await siteJSON("merchant", `${base(w, p, t)}/total-quotes`, "POST", { summaryDigest: digest } satisfies components["schemas"]["MarketingTotalQuoteInput"], { "Idempotency-Key": key }, signal) as MarketingTotalQuote,
 confirm: async (w: string, p: string, t: string, quote: string, key: string, signal?: AbortSignal) => await siteJSON("merchant", `${base(w, p, t)}/total-quotes/${encodeURIComponent(quote)}/confirm`, "POST", {}, { "Idempotency-Key": key }, signal) as MarketingQuoteReceipt,
}

export type WaitRecoveryPage = components["schemas"]["MarketingWaitRecoveryPage"]
export type WaitRecoveryOffer = components["schemas"]["MarketingWaitRecoveryOffer"]
export type WaitRecoveryQuote = components["schemas"]["MarketingWaitRecoveryQuote"]
export type WaitRecoveryQuoteInput = components["schemas"]["MarketingWaitRecoveryQuoteInput"]

export const waitRecoveryQuotes = {
  list: async (workspace: string, project: string, after: string | null, signal?: AbortSignal) => {
    const path = `/api/v1/workspaces/${encodeURIComponent(workspace)}/projects/${encodeURIComponent(project)}/wait-recoveries`
    return await siteJSON("merchant", after ? `${path}?${new URLSearchParams({ after })}` : path, "GET", undefined, {}, signal) as WaitRecoveryPage
  },
  offer: async (workspace: string, project: string, task: string, signal?: AbortSignal) =>
    await siteJSON("merchant", `${base(workspace, project, task)}/wait-recovery`, "GET", undefined, {}, signal) as WaitRecoveryOffer,
  create: async (workspace: string, project: string, task: string, input: WaitRecoveryQuoteInput, key: string, signal?: AbortSignal) =>
    await siteJSON("merchant", `${base(workspace, project, task)}/wait-recovery-quotes`, "POST", input, { "Idempotency-Key": key }, signal) as WaitRecoveryQuote,
  confirm: async (workspace: string, project: string, task: string, quote: string, key: string, signal?: AbortSignal) =>
    await siteJSON("merchant", `${base(workspace, project, task)}/wait-recovery-quotes/${encodeURIComponent(quote)}/confirm`, "POST", {}, { "Idempotency-Key": key }, signal) as MarketingQuoteReceipt,
}

export type WaitRecoveryPort = typeof waitRecoveryQuotes
