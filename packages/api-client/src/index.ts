import createClient, { type ClientOptions } from "openapi-fetch"
import type { paths } from "./schema.d.ts"

export type { components, operations, paths } from "./schema.d.ts"

export function createAPIClient(options: ClientOptions = {}) {
  return createClient<paths>({
    cache: "no-store",
    credentials: "same-origin",
    ...options,
  })
}
