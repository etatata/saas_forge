import type { components } from "./schema.d.ts"
import { siteJSON } from "./auth.ts"
export type OperationParameter = components["schemas"]["OperationParameter"]
export type ParameterInput = components["schemas"]["OperationParameterInput"]
const base = "/api/v1/admin/operations/parameters"
const path = (key: string) => `${base}/${encodeURIComponent(key)}/versions`
export const operationParametersAPI = {
  current: async (signal?: AbortSignal) => await siteJSON("admin", base, "GET", undefined, {}, signal) as OperationParameter[],
  history: async (key: string, signal?: AbortSignal) => await siteJSON("admin", path(key), "GET", undefined, {}, signal) as OperationParameter[],
  save: async (key: string, input: ParameterInput) => await siteJSON("admin", path(key), "POST", input) as OperationParameter,
  publish: async (key: string, version: string) => await siteJSON("admin", `${path(key)}/${encodeURIComponent(version)}/publish`, "POST", {}) as OperationParameter,
  rollback: async (key: string, version: string, expectedVersion: string, reason: string) => await siteJSON("admin", `${path(key)}/${encodeURIComponent(version)}/rollback`, "POST", { expectedVersion, reason } satisfies components["schemas"]["OperationParameterRollbackInput"]) as OperationParameter,
}
