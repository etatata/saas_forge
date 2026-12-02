import { safeAdminReturnTo } from "../../../packages/api-client/src/admin-return-path.ts"
import { defaultLocale, supportedLocales, type Locale } from "./i18n.ts"

export const adminDefaultLocale = defaultLocale
export type AdminLocale = Locale

const adminSegment = "/admin"
const legacyAdminSegment = "/admin"

export function resolveAdminLocale(value: string): AdminLocale | null {
  return supportedLocales.includes(value as AdminLocale) ? (value as AdminLocale) : null
}

export function parseAdminLocalePath(pathname: string): { locale: AdminLocale; pathname: string } | null {
  const match = /^\/([^/]+)\/admin(?:\/.*)?$/.exec(pathname)
  if (!match) return null
  const locale = resolveAdminLocale(match[1])
  return locale ? { locale, pathname } : null
}

export function adminLocalePath(requestedLocale: string, suffix = "") {
  const locale = resolveAdminLocale(requestedLocale) ?? adminDefaultLocale
  const normalizedSuffix = suffix ? `/${suffix.replace(/^\/+/, "")}` : ""
  return `/${locale}${adminSegment}${normalizedSuffix}`
}

export function isCanonicalAdminPath(pathname: string) {
  return Boolean(parseAdminLocalePath(pathname))
}

export { safeAdminReturnTo }

export function localizedAdminHref(locale: string, href: string) {
  const suffix = href
    .replace(/^\/(?:zh-CN|en-US)\/admin(?=[/?#]|$)/, "")
    .replace(/^\/admin\/(?:zh-CN|en-US)(?=[/?#]|$)/, "")
    .replace(/^\/admin(?=[/?#]|$)/, "")
  return adminLocalePath(locale) + suffix
}

export function adminSwitchPath(locale: string, pathname: string, searchParams: URLSearchParams) {
  const query = new URLSearchParams()
  for (const [name, value] of searchParams) {
    if (name === "returnTo") {
      if (safeAdminReturnTo(value)) query.append(name, localizedAdminHref(locale, value))
    } else query.append(name, value)
  }
  const suffix = query.toString()
  return localizedAdminHref(locale, pathname) + (suffix ? `?${suffix}` : "")
}

function legacySuffix(pathname: string) {
  const localized = new RegExp(`^${legacyAdminSegment}/(zh-CN|en-US)(/.*)?$`).exec(pathname)
  if (localized) return { locale: localized[1], suffix: localized[2] ?? "" }
  if (pathname === legacyAdminSegment || pathname === `${legacyAdminSegment}/`) return { locale: adminDefaultLocale, suffix: "" }
  return { locale: adminDefaultLocale, suffix: pathname.startsWith(`${legacyAdminSegment}/`) ? pathname.slice(legacyAdminSegment.length) : "" }
}

function copySafeQuery(searchParams: URLSearchParams | undefined) {
  if (!searchParams) return ""
  const copied = new URLSearchParams()
  for (const [key, value] of searchParams.entries()) {
    if (key === "returnTo") {
      if (!safeAdminReturnTo(value)) continue
      const localized = /^\/(zh-CN|en-US)\/admin(?=[/?#]|$)/.exec(value)?.[1]
      const legacyLocalized = /^\/admin\/(zh-CN|en-US)(?=[/?#]|$)/.exec(value)?.[1]
      copied.append(key, localizedAdminHref(localized ?? legacyLocalized ?? adminDefaultLocale, value))
      continue
    }
    copied.append(key, value)
  }
  const query = copied.toString()
  return query ? `?${query}` : ""
}

export function legacyAdminPath(pathname: string, searchParams?: URLSearchParams) {
  const { locale, suffix } = legacySuffix(pathname)
  return `${adminLocalePath(locale, suffix)}${copySafeQuery(searchParams)}`
}

export function legacyAdminRedirect(pathname: string, searchParams?: URLSearchParams) {
  return { status: 308 as const, location: legacyAdminPath(pathname, searchParams) }
}
