import { resolveLocale } from "./i18n.ts"

export type LocaleAuthMode = "login" | "register" | "reset-password" | "verify-email" | "magic-link"

function safeReturnTo(value: string | undefined) {
  if (!value || !value.startsWith("/") || value.startsWith("//")) return ""
  return value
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
