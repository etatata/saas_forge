import { resolveLocale } from "./i18n.ts"

export type LocaleAuthMode = "login" | "register" | "reset-password" | "verify-email"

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
