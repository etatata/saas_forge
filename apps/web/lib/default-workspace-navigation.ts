import { safeReturnTo } from "./locale-auth.ts"
import { resolveLocale } from "./i18n.ts"
import { userWorkspacePath } from "./user-surface.ts"

export function sameLocaleReturnTo(value: string | null | undefined, requestedLocale: string) {
  const safe = safeReturnTo(value)
  if (!safe) return ""
  const pathname = new URL(safe, "https://user.invalid").pathname
  const prefix = `/${resolveLocale(requestedLocale)}`
  return pathname === prefix || pathname.startsWith(prefix + "/") ? safe : ""
}

export async function authenticatedDestination(locale: string, returnTo: string | null | undefined, resolveId: () => Promise<string>) {
  return sameLocaleReturnTo(returnTo, locale) || userWorkspacePath(locale, await resolveId(), "ai")
}
