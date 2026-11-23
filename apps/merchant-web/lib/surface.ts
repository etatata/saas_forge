export type Surface = "merchant" | "admin"
export type SurfaceHosts = { merchant: string; admin: string }
export type RouteDecision = { kind: "allow"; surface: Surface } | { kind: "redirect"; location: string } | { kind: "reject" }

const localOrigins = { merchant: "http://localhost:3000", admin: "http://admin.localhost:3000" }

function host(origin: string) {
  const url = new URL(origin)
  if ((url.protocol !== "https:" && url.protocol !== "http:") || url.origin !== origin.replace(/\/$/, "")) {
    throw new Error(`site origin must be a bare scheme://host[:port]: ${origin}`)
  }
  return url.host
}

// Rewrites can only match on hostname, so the two consoles must differ by hostname, not just port.
export function surfaceHosts(env: Record<string, string | undefined>): SurfaceHosts {
  const merchant = host(env.MERCHANT_ORIGIN || localOrigins.merchant)
  const admin = host(env.ADMIN_ORIGIN || localOrigins.admin)
  if (merchant.split(":")[0] === admin.split(":")[0]) throw new Error("MERCHANT_ORIGIN and ADMIN_ORIGIN must use different hostnames")
  return { merchant, admin }
}

export function hostname(value: string) {
  return value.split(":")[0]
}

const within = (path: string, prefix: string) => path === prefix || path.startsWith(`${prefix}/`)
const shared = (path: string) => path.startsWith("/_next/") || path === "/favicon.ico"

export function routeRequest(requestHost: string | null, path: string, hosts: SurfaceHosts): RouteDecision {
  const current = requestHost?.toLowerCase()
  const admin = within(path, "/admin") || within(path, "/api/v1/admin")
  if (current === hosts.merchant) return admin ? { kind: "reject" } : { kind: "allow", surface: "merchant" }
  if (current !== hosts.admin) return { kind: "reject" }
  if (path === "/") return { kind: "redirect", location: "/admin" }
  return admin || shared(path) ? { kind: "allow", surface: "admin" } : { kind: "reject" }
}

export function contentSecurityPolicy(surface: Surface, nonce: string, dev: boolean) {
  const media = surface === "admin" ? ["img-src 'self' data:", "media-src 'none'", "frame-ancestors 'none'"] : ["img-src 'self' blob: data:", "media-src 'self' blob:", "frame-ancestors 'self'"]
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ""}`,
    "style-src 'self' 'unsafe-inline'",
    ...media,
    "font-src 'self'",
    "connect-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    ...(dev ? [] : ["upgrade-insecure-requests"]),
  ].join("; ")
}
