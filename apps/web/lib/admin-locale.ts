import { safeAdminReturnTo } from "../../../packages/api-client/src/admin-return-path.ts"
import { supportedLocales, type Locale } from "./i18n.ts"

export const adminDefaultLocale = "zh-CN" as const

export type AdminLocale = Locale

const adminPrefix = "/admin"

export function resolveAdminLocale(value: string): AdminLocale | null {
  return supportedLocales.includes(value as AdminLocale) ? (value as AdminLocale) : null
}

export function parseAdminLocalePath(pathname: string): { locale: AdminLocale; pathname: string } | null {
  const match = /^\/admin\/([^/]+)(\/.*)?$/.exec(pathname)
  if (!match) return null
  const locale = resolveAdminLocale(match[1])
  if (!locale) return null
  return { locale, pathname }
}

export function adminLocalePath(requestedLocale: string, suffix = "") {
  const locale = resolveAdminLocale(requestedLocale) ?? adminDefaultLocale
  const normalizedSuffix = suffix ? `/${suffix.replace(/^\/+/, "")}` : ""
  return `${adminPrefix}/${locale}${normalizedSuffix}`
}

function looksLikeLocaleSegment(segment: string) {
  return /^[A-Za-z]{2}(?:-[A-Za-z0-9]+)+$/.test(segment)
}

export function isUnsupportedAdminLocalePath(pathname: string) {
  const match = /^\/admin\/([^/]+)(?:\/|$)/.exec(pathname)
  return Boolean(match && looksLikeLocaleSegment(match[1]) && !resolveAdminLocale(match[1]))
}

export function isCanonicalAdminPath(pathname: string) {
  return Boolean(parseAdminLocalePath(pathname))
}

export { safeAdminReturnTo }

export function localizedAdminHref(locale: string, href: string) {
  const suffix = href.replace(/^\/admin(?:\/(?:zh-CN|en-US)(?=[/?#]|$))?/, "")
  return adminLocalePath(locale) + suffix
}

export function adminSwitchPath(locale: string, pathname: string, searchParams: URLSearchParams) {
  const query = new URLSearchParams()
  for (const [name, value] of searchParams) {
    if (name === "returnTo") {
      if (safeAdminReturnTo(value)) query.append(name, localizedAdminHref(locale, value))
    } else {
      query.append(name, value)
    }
  }
  const suffix = query.toString()
  return localizedAdminHref(locale, pathname) + (suffix ? `?${suffix}` : "")
}

function legacySuffix(pathname: string) {
  if (pathname === adminPrefix || pathname === `${adminPrefix}/`) return ""
  return pathname.startsWith(`${adminPrefix}/`) ? pathname.slice(adminPrefix.length) : ""
}

function copySafeQuery(searchParams: URLSearchParams | undefined) {
  if (!searchParams) return ""
  const copied = new URLSearchParams()
  for (const [key, value] of searchParams.entries()) {
    if (key === "returnTo" && !safeAdminReturnTo(value)) continue
    copied.append(key, value)
  }
  const query = copied.toString()
  return query ? `?${query}` : ""
}

export function legacyAdminPath(pathname: string, searchParams?: URLSearchParams) {
  return `${adminLocalePath(adminDefaultLocale, legacySuffix(pathname))}${copySafeQuery(searchParams)}`
}

export function legacyAdminRedirect(pathname: string, searchParams?: URLSearchParams) {
  return { status: 308 as const, location: legacyAdminPath(pathname, searchParams) }
}
