import { hostname, surfaceHosts } from "./surface.ts"

type Environment = Record<string, string | undefined>
function backend(value: string | undefined, fallback: string, key: string) {
 const raw = value === undefined ? fallback : value
 let url: URL
 try { url = new URL(raw) } catch { throw new Error(`${key} must be an HTTP origin`) }
 if (!["http:", "https:"].includes(url.protocol) || url.username || url.password || url.search || url.hash || url.pathname !== "/") throw new Error(`${key} must be a bare HTTP origin without credentials`)
 return url.origin
}

// Rewrites are fixed at build time. Never route a failed request to the other identity domain.
export function apiRewrites(env: Environment) {
 if (env.BACKEND_URL !== undefined) throw new Error("BACKEND_URL is retired; use USER_BACKEND_URL and ADMIN_BACKEND_URL")
 if (env.MERCHANT_BACKEND_URL !== undefined) throw new Error("MERCHANT_BACKEND_URL is retired; use USER_BACKEND_URL")
 const hosts = surfaceHosts(env)
 const user = backend(env.USER_BACKEND_URL, "http://127.0.0.1:8080", "USER_BACKEND_URL")
 const admin = backend(env.ADMIN_BACKEND_URL, "http://127.0.0.1:8081", "ADMIN_BACKEND_URL")
 if (user === admin) throw new Error("User and Admin API upstreams must be distinct")
 const on = (host: string) => [{ type: "host" as const, value: hostname(host) }]
 return [
  { source:"/api/v1/auth/:path*",has:on(hosts.merchant),destination:`${user}/api/v1/auth/:path*` },
  { source:"/api/v1/workspaces",has:on(hosts.merchant),destination:`${user}/api/v1/workspaces` },
  { source:"/api/v1/workspaces/:path*",has:on(hosts.merchant),destination:`${user}/api/v1/workspaces/:path*` },
  { source:"/api/v1/admin/:path*",has:on(hosts.admin),destination:`${admin}/api/v1/admin/:path*` },
 ]
}
