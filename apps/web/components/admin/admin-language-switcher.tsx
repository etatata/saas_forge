"use client"

import { usePathname, useSearchParams } from "next/navigation"
import { LanguageDropdown } from "@/components/language-dropdown"
import { resolveLocale, supportedLocales } from "@/lib/i18n"
import { adminSwitchPath } from "@/lib/admin-locale"

export function AdminLanguageSwitcher({ locale }: { locale: string }) {
  const pathname = usePathname()
  const search = useSearchParams()
  const query = new URLSearchParams(search.toString())
  const links = supportedLocales.map(target => ({ target, href: adminSwitchPath(target, pathname, query) }))
  return <LanguageDropdown locale={resolveLocale(locale)} links={links} />
}
