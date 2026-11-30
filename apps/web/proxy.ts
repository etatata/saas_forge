import { NextResponse, type NextRequest } from "next/server"
import { contentSecurityPolicy, routeRequest, surfaceHosts, type SurfaceHosts } from "@/lib/surface"
import { requestHeadersForPathname } from "@/lib/i18n"

let hosts: SurfaceHosts | null | undefined

function configuredHosts() {
  if (hosts === undefined) {
    try { hosts = surfaceHosts(process.env) } catch (error) { console.error(error); hosts = null }
  }
  return hosts
}

export function proxy(request: NextRequest) {
  const current = configuredHosts()
  const decision = current ? routeRequest(request.headers.get("host"), request.nextUrl.pathname, current, request.nextUrl.searchParams) : { kind: "reject" as const }
  if (decision.kind === "reject") return new NextResponse("Not Found", { status: 404, headers: { "Cache-Control": "no-store", "Content-Type": "text/plain; charset=utf-8" } })
  if (decision.kind === "redirect") return NextResponse.redirect(new URL(decision.location, request.url), 308)
  if (request.nextUrl.pathname.startsWith("/api/") || request.nextUrl.pathname.startsWith("/_next/")) return NextResponse.next()
  const nonce = Buffer.from(crypto.randomUUID()).toString("base64")
  const policy = contentSecurityPolicy(decision.surface, nonce, process.env.NODE_ENV === "development", process.env.PROJECT_FILE_BROWSER_ORIGINS)
  const forwarded = requestHeadersForPathname(request.nextUrl.pathname, request.headers)
  forwarded.set("x-nonce", nonce)
  forwarded.set("Content-Security-Policy", policy)
  const response = NextResponse.next({ request: { headers: forwarded } })
  response.headers.set("Content-Security-Policy", policy)
  return response
}

export const config = {
  matcher: [{ source: "/((?!_next/static|_next/image|favicon.ico).*)" }],
}
