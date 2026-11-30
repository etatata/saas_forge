import { localeSwitchPath } from "@/lib/locale-auth.ts"
import { resolveLocale, supportedLocales, type Locale } from "@/lib/i18n.ts"
import { LanguageDropdown } from "@/components/language-dropdown"

export type LocaleSwitcherViewProps = {
  locale: string
  enabledLocales: readonly string[]
  pathname: string
  searchParams?: URLSearchParams
  onNavigate?: (target: Locale, href: string) => void
}

export function LocaleSwitcherView({ locale: requestedLocale, enabledLocales, pathname, searchParams = new URLSearchParams(), onNavigate }: LocaleSwitcherViewProps) {
  const locale = resolveLocale(requestedLocale)
  const available = supportedLocales.filter(candidate => enabledLocales.includes(candidate))
  const links = available.flatMap(target => {
    const href = localeSwitchPath(pathname, target, searchParams, available)
    return href ? [{ target, href }] : []
  })
  return <LanguageDropdown locale={locale} links={links} onNavigate={onNavigate} />
}
