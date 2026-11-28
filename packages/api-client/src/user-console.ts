import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type UserSubscription = components["schemas"]["UserSubscription"]
export type UserCatalogSkill = components["schemas"]["PublishedSkill"]
export type UserCatalogSkillPage = components["schemas"]["PublishedSkillPage"]
export type UserAIRun = components["schemas"]["AIRun"]
export type UserAIRunPage = components["schemas"]["AIRunPage"]
export type UserCreditUsage = components["schemas"]["MerchantCreditUsage"]

function workspacePath(workspaceId: string, suffix: string) {
  return `/api/v1/workspaces/${encodeURIComponent(workspaceId)}${suffix}`
}

function withCursor(path: string, cursor: string) {
  return cursor ? `${path}?${new URLSearchParams({ cursor }).toString()}` : path
}

export async function getUserSubscription(workspaceId: string, signal?: AbortSignal) {
  return await siteJSON("merchant", workspacePath(workspaceId, "/subscription"), "GET", undefined, {}, signal) as UserSubscription
}

export async function listUserCatalogSkills(workspaceId: string, cursor = "", signal?: AbortSignal) {
  return await siteJSON("merchant", withCursor(workspacePath(workspaceId, "/catalog/skills"), cursor), "GET", undefined, {}, signal) as UserCatalogSkillPage
}

export async function listUserAIRuns(workspaceId: string, cursor = "", signal?: AbortSignal) {
  return await siteJSON("merchant", withCursor(workspacePath(workspaceId, "/ai/runs"), cursor), "GET", undefined, {}, signal) as UserAIRunPage
}

export async function readUserCredits(workspaceId: string, cursor = "", signal?: AbortSignal) {
  return await siteJSON("merchant", withCursor(workspacePath(workspaceId, "/credits"), cursor), "GET", undefined, {}, signal) as UserCreditUsage
}
