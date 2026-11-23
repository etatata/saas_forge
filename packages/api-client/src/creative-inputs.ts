import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"
import { creativeError } from './creative-errors.ts'

export type CreativeDraft = components["schemas"]["CreativeDraft"]
export type CreativeDraftMetadata = components["schemas"]["CreativeDraftMetadata"]
export type CreativeDraftWrite = components["schemas"]["CreativeDraftWrite"]
export type CreativeInputContent = components["schemas"]["CreativeInputContent"]
export type CreativeInputAttachment = components["schemas"]["CreativeInputAttachment"]
export type CreativeInputMention = components["schemas"]["CreativeInputMention"]
export type CreativeInputSummary = components["schemas"]["CreativeInputSummary"]
export type CreativeInputSkill = components["schemas"]["CreativeInputSkill"]
const root = (wid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}`
const id = encodeURIComponent
export type CreativeDraftPage = { items: CreativeDraftMetadata[]; nextCursor: string | null }
export const creativeInputAPI = {
  get: async (wid: string, draft: string, signal?: AbortSignal) => await siteJSON("merchant", `${root(wid)}/creative-drafts/${id(draft)}`, "GET", undefined, {}, signal) as CreativeDraft,
  list: async (wid: string, cursor = "", signal?: AbortSignal) => await siteJSON("merchant", `${root(wid)}/creative-drafts${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ""}`, "GET", undefined, {}, signal) as CreativeDraftPage,
  save: async (wid: string, draft: string, input: CreativeDraftWrite, signal?: AbortSignal) => await siteJSON("merchant", `${root(wid)}/creative-drafts/${id(draft)}`, "PUT", input, {}, signal) as CreativeDraft,
  summary: async (wid: string, draft: string, revision: string, signal?: AbortSignal) => await siteJSON("merchant", `${root(wid)}/creative-drafts/${id(draft)}/summary?revision=${encodeURIComponent(revision)}`, "GET", undefined, {}, signal) as CreativeInputSummary,
  skills: async (wid: string, signal?: AbortSignal, skillVersionId?: string | null) => await siteJSON("merchant", `${root(wid)}/creative-input-skills${skillVersionId ? `?skillVersionId=${encodeURIComponent(skillVersionId)}` : ""}`, "GET", undefined, {}, signal) as { items: CreativeInputSkill[] },
}
export function creativeInputError(error: unknown) { return creativeError(error, '创作草稿', '保存或读取') }
