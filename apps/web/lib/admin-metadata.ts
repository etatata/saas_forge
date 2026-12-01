import type { Metadata } from "next"

import type { ConsoleSectionId } from "../../../packages/api-client/src/admin-console.ts"
import { getAdminMessages } from "./admin-messages.ts"
import { adminAuthMessages } from "./admin-auth-messages.ts"
import { adminLocalePath } from "./admin-locale.ts"
import { resolveLocale } from "./i18n.ts"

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
    const titles = getAdminMessages(locale).navigation.sections
    const title = page === "login" || page === "activate" || page === "verify" || page === "reset" || page === "callDetail"
      ? adminAuthMessages(locale)[page] : titles[page]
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
