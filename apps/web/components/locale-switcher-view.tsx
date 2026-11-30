import { localeSwitchPath } from "@/lib/locale-auth.ts"
import { resolveLocale, supportedLocales, type Locale } from "@/lib/i18n.ts"

export type LocaleSwitcherViewProps = {
  locale: string
  enabledLocales: readonly string[]
  pathname: string
  searchParams?: URLSearchParams
  onNavigate?: (target: Locale, href: string) => void
}

const labels = {
  "zh-CN": { group: "语言", "zh-CN": "简体中文", "en-US": "English" },
  "en-US": { group: "Language", "zh-CN": "简体中文", "en-US": "English" },
} as const

export function LocaleSwitcherView({ locale: requestedLocale, enabledLocales, pathname, searchParams = new URLSearchParams(), onNavigate }: LocaleSwitcherViewProps) {
  const locale = resolveLocale(requestedLocale)
  const copy = labels[locale]
  const available = supportedLocales.filter(candidate => enabledLocales.includes(candidate))
  if (!available.length) return null

  const links = available.map(target => ({ target, href: localeSwitchPath(pathname, target, searchParams, available) })).filter((entry): entry is { target: (typeof supportedLocales)[number]; href: string } => Boolean(entry.href))
  if (!links.length) return null

  return <nav aria-label={copy.group} className="flex items-center gap-1 text-sm">
    {links.map(({ target, href }) => <a key={target} href={href} lang={target} hrefLang={target} aria-current={target === locale ? "page" : undefined} aria-label={copy[target]} className="rounded-md px-2 py-1 hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
      onClick={onNavigate && (event => {
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return
        event.preventDefault()
        onNavigate(target, href)
      })}>{copy[target]}</a>)}
  </nav>
}
