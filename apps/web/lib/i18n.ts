export const supportedLocales = ["zh-CN", "en-US"] as const
export type Locale = (typeof supportedLocales)[number]
export const defaultLocale: Locale = "en-US"
export const localeRequestHeader = "x-saasforge-locale"

export function resolveLocale(value: string): Locale {
  return supportedLocales.includes(value as Locale) ? (value as Locale) : defaultLocale
}

export function localeForPathname(pathname: string): Locale {
  const segments = pathname.split("/").filter(Boolean)
  const candidate = segments[0] === "admin" ? segments[1] : segments[0]
  return resolveLocale(candidate ?? defaultLocale)
}

export function documentLocaleForPathname(pathname: string): Locale {
  return localeForPathname(pathname)
}

export function requestHeadersForPathname(pathname: string, incoming?: Headers): Headers {
  const forwarded = new Headers(incoming)
  forwarded.set(localeRequestHeader, documentLocaleForPathname(pathname))
  return forwarded
}

export function resolveDocumentLocale(value: string | null | undefined): Locale {
  return resolveLocale(value ?? defaultLocale)
}
