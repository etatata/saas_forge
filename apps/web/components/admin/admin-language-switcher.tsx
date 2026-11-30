"use client"

import { usePathname, useSearchParams } from "next/navigation"
import { supportedLocales } from "@/lib/i18n"
import { adminSwitchPath } from "@/lib/admin-locale"

export function AdminLanguageSwitcher({ locale }: { locale: string }) {
  const pathname = usePathname()
  const search = useSearchParams()
  return <nav aria-label={locale === "en-US" ? "Language" : "语言"} className="flex gap-2 text-sm">
    {supportedLocales.map(target => <a key={target} lang={target} hrefLang={target}
      aria-current={target === locale ? "page" : undefined}
      href={adminSwitchPath(target, pathname, new URLSearchParams(search.toString()))}
      className="rounded px-2 py-1 hover:bg-muted focus-visible:outline-2">
      {target === "en-US" ? "English" : "简体中文"}
    </a>)}
  </nav>
}
