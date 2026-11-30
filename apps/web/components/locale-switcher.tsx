"use client"

import { useEffect } from "react"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import { magicLinkAttempt } from "@/lib/magic-link-attempt"
import type { Locale } from "@/lib/i18n"
import { LocaleSwitcherView } from "./locale-switcher-view"

export function LocaleSwitcher({ locale, enabledLocales }: { locale: string; enabledLocales: readonly string[] }) {
  const pathname = usePathname() ?? `/${locale}`
  const searchParams = useSearchParams()
  const router = useRouter()
  const token = pathname === `/${locale}/magic-link` ? searchParams.get("token") : null
  useEffect(() => { document.documentElement.lang = locale }, [locale])
  function switchMagicLink(target: Locale, href: string) {
    if (!token) return
    magicLinkAttempt(token, target).locale = target
    router.replace(href)
  }
  return <LocaleSwitcherView locale={locale} enabledLocales={enabledLocales} pathname={pathname} searchParams={new URLSearchParams(searchParams.toString())} onNavigate={token ? switchMagicLink : undefined} />
}
