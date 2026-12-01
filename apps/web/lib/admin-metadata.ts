import type { Metadata } from "next"

import type { ConsoleSectionId } from "../../../packages/api-client/src/admin-console.ts"
import { adminLocalePath } from "./admin-locale.ts"
import { resolveLocale } from "./i18n.ts"
import { loadMessages } from "../i18n/request.ts"

function readMessage(messages: unknown, key: string) {
  let current = messages
  const segments = key.split(".")
  for (const [index, segment] of segments.entries()) {
    if (!current || typeof current !== "object" || Array.isArray(current)) return key
    const object = current as Record<string, unknown>
    const remaining = segments.slice(index).join(".")
    if (typeof object[remaining] === "string") return object[remaining]
    current = object[segment]
  }
  return typeof current === "string" ? current : key
}

export function adminLocaleMetadata(requestedLocale: string): Metadata {
  const locale = resolveLocale(requestedLocale)
  const english = locale === "en-US"
  const title = english ? "SaaSForge Admin" : "SaaSForge 后台"
  return {
    title: { default: title, template: `%s · ${title}` },
    description: english ? "SaaSForge administration console" : "SaaSForge 运营管理后台",
    robots: { index: false, follow: false },
    alternates: {
      canonical: `/${locale}/admin`,
      languages: { "zh-CN": "/zh-CN/admin", "en-US": "/en-US/admin" },
    },
  }
}

type AdminPage = ConsoleSectionId | "login" | "activate" | "verify" | "reset" | "callDetail"

export function adminPageMetadata(page: AdminPage, suffix: string) {
  return async ({ params }: { params: Promise<{ locale: string; id?: string }> }): Promise<Metadata> => {
    const { locale, id } = await params
    const messages = await loadMessages(locale)
    const t = (key: string) => readMessage((messages.admin ?? {}) as Record<string, unknown>, key)
    const title = page === "login" || page === "activate" || page === "verify" || page === "reset" || page === "callDetail"
      ? t(`auth.${page}`) : t(`navigation.sections.${page}`)
    const pathname = id ? suffix.replace("[id]", encodeURIComponent(id)) : suffix
    return {
      title,
      alternates: {
        canonical: adminLocalePath(locale, pathname),
        languages: { "zh-CN": adminLocalePath("zh-CN", pathname), "en-US": adminLocalePath("en-US", pathname) },
      },
    }
  }
}
