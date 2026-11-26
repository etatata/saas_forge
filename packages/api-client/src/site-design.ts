import type { components, paths } from "./saasforge-schema.d.ts"
import { siteJSON } from "./auth.ts"

export type PublicSiteDesign = components["schemas"]["PublicSiteDesign"]
export type SiteDesignInput = components["schemas"]["SiteDesignInput"]
export type SiteDesignAction = paths["/admin/site-design/{action}"]["post"]["parameters"]["path"]["action"]

export function readPublicSiteDesign(locale: "zh-CN" | "en-US" = "zh-CN", signal?: AbortSignal) {
  return siteJSON("merchant", `/api/v1/site-design?locale=${encodeURIComponent(locale)}`, "GET", undefined, {}, signal) as Promise<PublicSiteDesign>
}

export function adminSiteDesignAction(action: SiteDesignAction, input: SiteDesignInput, signal?: AbortSignal) {
  return siteJSON("admin", `/api/v1/admin/site-design/${action}`, "POST", input, { "Idempotency-Key": input.idempotency_key }, signal) as Promise<{ item: SiteDesignInput; status: string }>
}
