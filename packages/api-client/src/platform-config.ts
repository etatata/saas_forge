import type { components } from "./schema.d.ts"
import { siteJSON } from "./auth.ts"

export type PlatformConfigVersion = components["schemas"]["PlatformConfigVersion"]
const base = "/api/v1/admin/platform-config"
const path = (namespace: string) => `${base}/${encodeURIComponent(namespace)}`
export const platformConfigAPI = {
  providers: (signal?: AbortSignal) => siteJSON("admin", "/api/v1/admin/providers", "GET", undefined, {}, signal) as Promise<components["schemas"]["AIProviderOverview"]>,
  probeAI: (namespace: string, revision: number, key: string) => siteJSON("admin", path(namespace) + "/test", "POST", {payload: {revision}}, {"Idempotency-Key": key}),
  current: async (namespace: string, signal?: AbortSignal) => await siteJSON("admin", path(namespace), "GET", undefined, {}, signal) as PlatformConfigVersion,
  history: async (namespace: string, signal?: AbortSignal) => await siteJSON("admin", `${path(namespace)}/history`, "GET", undefined, {}, signal) as { items: PlatformConfigVersion[] },
  draft: async (namespace: string, payload: Record<string, unknown>, reason: string, key: string) => await siteJSON("admin", `${path(namespace)}/draft`, "POST", { payload, reason }, { "Idempotency-Key": key }) as PlatformConfigVersion,
  test: async (namespace: string, payload: Record<string, unknown>) => await siteJSON("admin", `${path(namespace)}/test`, "POST", { payload }) as { status: "passed" },
  publish: async (namespace: string, revision: number, expectedRevision: number, reason: string, key: string) => await siteJSON("admin", `${path(namespace)}/publish`, "POST", { revision, expectedRevision, reason }, { "Idempotency-Key": key }) as PlatformConfigVersion,
  rollback: async (namespace: string, revision: number, expectedRevision: number, reason: string, key: string) => await siteJSON("admin", `${path(namespace)}/rollback`, "POST", { revision, expectedRevision, reason }, { "Idempotency-Key": key }) as PlatformConfigVersion,
}

export type StorageCutoverStatus = components["schemas"]["StorageCutoverStatus"]
export type StorageCutoverAction = "probe" | "maintenance/open" | "maintenance/cancel" | "maintenance/confirm"
export const storageCutoverAPI = {
  status: (revision: number, signal?: AbortSignal) => siteJSON("admin", path("storage") + "/cutover?revision=" + revision, "GET", undefined, {}, signal) as Promise<StorageCutoverStatus>,
  change: (action: StorageCutoverAction, body: components["schemas"]["StorageCutoverInput"], key: string) => siteJSON("admin", path("storage") + "/" + action, "POST", body, {"Idempotency-Key": key}) as Promise<StorageCutoverStatus>,
}
