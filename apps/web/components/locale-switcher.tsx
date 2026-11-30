"use client"

import { usePathname, useSearchParams } from "next/navigation"
import { LocaleSwitcherView } from "./locale-switcher-view"

export function LocaleSwitcher({ locale, enabledLocales }: { locale: string; enabledLocales: readonly string[] }) {
  const pathname = usePathname() ?? `/${locale}`
  const searchParams = useSearchParams()
  return <LocaleSwitcherView locale={locale} enabledLocales={enabledLocales} pathname={pathname} searchParams={new URLSearchParams(searchParams.toString())} />
}
