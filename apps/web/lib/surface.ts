import { consoleSectionDefinitions } from "../../../packages/api-client/src/admin-console.ts"
import { isCanonicalAdminPath, legacyAdminRedirect } from "./admin-locale.ts"

export type Surface = "user" | "admin"
export type SurfaceHosts = { user: string; admin: string }
export type RouteDecision = { kind: "allow"; surface: Surface } | { kind: "redirect"; location: string } | { kind: "reject" }

const localOrigins = { user: "http://localhost:3000", admin: "http://admin.localhost:3000" }

function host(origin: string) {
  const url = new URL(origin)
  if ((url.protocol !== "https:" && url.protocol !== "http:") || url.origin !== origin.replace(/\/$/, "")) {
    throw new Error(`site origin must be a bare scheme://host[:port]: ${origin}`)
  }
  return url.host
}

// Rewrites can only match on hostname, so the two consoles must differ by hostname, not just port.
export function surfaceHosts(env: Record<string, string | undefined>): SurfaceHosts {
  const user = host(env.USER_ORIGIN || localOrigins.user)
  const admin = host(env.ADMIN_ORIGIN || localOrigins.admin)
  if (user.split(":")[0] === admin.split(":")[0]) throw new Error("USER_ORIGIN and ADMIN_ORIGIN must use different hostnames")
  return { user, admin }
}

export function hostname(value: string) {
  return value.split(":")[0]
}

const legacyAdminRoots = new Set<string>([
  ...consoleSectionDefinitions.map(section => section.href),
  "/admin/login", "/admin/activate", "/admin/verify-email", "/admin/reset-password",
])

const within = (path: string, prefix: string) => path === prefix || path.startsWith(`${prefix}/`)
const shared = (path: string) => path.startsWith("/_next/") || path === "/favicon.ico"

export function routeRequest(requestHost: string | null, path: string, hosts: SurfaceHosts, searchParams?: URLSearchParams): RouteDecision {
  const current = requestHost?.toLowerCase()
  const adminPage = within(path, "/admin")
  const adminAPI = within(path, "/api/v1/admin")
  const admin = adminPage || adminAPI
  if (current === hosts.user) return admin ? { kind: "reject" } : { kind: "allow", surface: "user" }
  if (current !== hosts.admin) return { kind: "reject" }
  if (path === "/") return { kind: "redirect", location: "/admin/zh-CN" }
  if (adminAPI || shared(path)) return { kind: "allow", surface: "admin" }
  if (!adminPage) return { kind: "reject" }
  if (isCanonicalAdminPath(path)) return { kind: "allow", surface: "admin" }
  const root = path.split("/").slice(0, 3).join("/").replace(/\/$/, "")
  if (!legacyAdminRoots.has(root)) return { kind: "reject" }
  return { kind: "redirect", location: legacyAdminRedirect(path, searchParams).location }
}

export function contentSecurityPolicy(surface: Surface, nonce: string, dev: boolean, fileOrigins = "") {
  const origins = new Set<string>()
  if (surface === "user") for (const entry of fileOrigins.split(",")) {
    const value = entry.trim()
    const url = URL.canParse(value) ? new URL(value) : null
    if (!url || value !== url.origin || url.hostname.includes("*")) continue
    const loopback = dev && url.protocol === "http:" && ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname)
    if (url.protocol === "https:" || loopback) origins.add(url.origin)
  }
  const files = origins.size ? " " + [...origins].join(" ") : ""
  const media = surface === "admin" ? ["img-src 'self' data:", "media-src 'none'", "frame-ancestors 'none'"] : [`img-src 'self' blob: data:${files}`, `media-src 'self' blob:${files}`, "frame-ancestors 'self'"]
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ""}`,
    "style-src 'self' 'unsafe-inline'",
    ...media,
    "font-src 'self'",
    `connect-src 'self'${files}`,
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    ...(dev ? [] : ["upgrade-insecure-requests"]),
  ].join("; ")
}
