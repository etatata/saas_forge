import createClient, { type ClientOptions } from "openapi-fetch"
import type { paths } from "./saasforge-schema.d.ts"

export function createSaaSForgeClient(options: ClientOptions = {}) {
  return createClient<paths>({ cache: "no-store", credentials: "same-origin", ...options })
}

export type SaaSForgePaths = paths
