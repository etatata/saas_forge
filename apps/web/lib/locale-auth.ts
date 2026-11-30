import { resolveLocale, supportedLocales, type Locale } from "./i18n.ts"

export type LocaleAuthMode = "login" | "register" | "reset-password" | "verify-email" | "magic-link"

const authPathModes = new Set<LocaleAuthMode>(["login", "register", "reset-password", "verify-email", "magic-link"])

function safeReturnTo(value: string | undefined) {
  if (!value || !value.startsWith("/") || value.startsWith("//")) return ""
  return value
}

function replaceLocalePrefix(pathname: string, locale: Locale) {
  const segments = pathname.split("/")
  if (segments[1] && supportedLocales.includes(segments[1] as Locale)) {
    segments[1] = locale
    return segments.join("/") || `/${locale}`
  }
  return `/${locale}${pathname.startsWith("/") ? pathname : `/${pathname}`}`
}

function rewriteReturnTo(value: string, locale: Locale) {
  const safe = safeReturnTo(value)
  if (!safe) return ""
  const match = /^\/(zh-CN|en-US)(?=\/|$)/.exec(safe)
  return match ? `/${locale}${safe.slice(match[0].length)}` : safe
}

/** Build a locale switch destination while keeping only query state allowed by the current route. */
export function localeSwitchPath(
  pathname: string,
  requestedLocale: string,
  searchParams: URLSearchParams = new URLSearchParams(),
  enabledLocales: readonly string[] = supportedLocales,
) {
  const locale = resolveLocale(requestedLocale)
  if (!enabledLocales.includes(locale)) return null
  const path = replaceLocalePrefix(pathname, locale)
  const route = path.split("/").filter(Boolean)[1] ?? ""
  if (route === "oauth" && path.split("/").filter(Boolean)[2] === "callback") return null

  const query = new URLSearchParams()
  if (authPathModes.has(route as LocaleAuthMode)) {
    for (const [key, value] of searchParams.entries()) {
      if (key === "token") query.append(key, value)
      if (key === "returnTo") {
        const rewritten = rewriteReturnTo(value, locale)
        if (rewritten) query.append(key, rewritten)
      }
    }
  } else {
    for (const [key, value] of searchParams.entries()) query.append(key, value)
  }
  const serialized = query.toString()
  return serialized ? `${path}?${serialized}` : path
}

export function localeAuthPath(requestedLocale: string, mode: LocaleAuthMode, returnTo?: string) {
  const locale = resolveLocale(requestedLocale)
  const path = `/${locale}/${mode}`
  const safe = safeReturnTo(returnTo)
  return safe ? `${path}?returnTo=${encodeURIComponent(safe)}` : path
}

export function localeOAuthCallbackPath(requestedLocale: string, returnTo?: string) {
  const locale = resolveLocale(requestedLocale)
  const path = `/${locale}/oauth/callback`
  const safe = safeReturnTo(returnTo)
  return safe ? `${path}?returnTo=${encodeURIComponent(safe)}` : path
}

export function legacyLocalePath(mode: LocaleAuthMode | "join" | "app", query: Record<string, string | string[] | undefined> = {}) {
  const locale = "zh-CN"
  const path = mode === "app" ? `/${locale}/app` : `/${locale}/${mode}`
  const params = new URLSearchParams()
  for (const key of ["token", "returnTo"]) {
    const value = query[key]
    if (typeof value === "string" && (key === "token" || safeReturnTo(value))) params.set(key, value)
  }
  const suffix = params.toString()
  return suffix ? `${path}?${suffix}` : path
}
