import type { Metadata } from "next"

import { resolveLocale } from "./i18n.ts"

export function adminLocaleMetadata(requestedLocale: string): Metadata {
  const locale = resolveLocale(requestedLocale)
  const english = locale === "en-US"
  const title = english ? "SaaSForge Admin" : "SaaSForge 后台"
  return {
    title: { default: title, template: `%s · ${title}` },
    description: english ? "SaaSForge administration console" : "SaaSForge 运营管理后台",
    robots: { index: false, follow: false },
    alternates: { canonical: `/admin/${locale}` },
  }
}
