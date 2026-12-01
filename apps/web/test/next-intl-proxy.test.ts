import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const proxy = readFileSync(new URL("../proxy.ts", import.meta.url), "utf8")
const routing = readFileSync(new URL("../i18n/routing.ts", import.meta.url), "utf8")

test("proxy composes next-intl middleware after host and API/static guards", () => {
  assert.match(proxy, /next-intl\/middleware|createMiddleware/)
  assert.match(routing, /localePrefix\s*:\s*["']always["']/)
  assert.match(routing, /localeDetection\s*:\s*false/)
  assert.match(proxy, /startsWith\("\/api\/"\)/)
  assert.match(proxy, /startsWith\("\/_next\/"\)/)
  assert.match(proxy, /routeRequest\(request\.headers\.get\("host"\)/)
  assert.match(proxy, /decision\.kind === "redirect"/)
  assert.match(proxy, /decision\.surface\s*===\s*["']user["']/)
})

test("proxy keeps the pathname locale as the request header source", () => {
  assert.match(proxy, /requestHeadersForPathname\(request\.nextUrl\.pathname/)
  assert.match(proxy, /forwarded\.set\("x-nonce"/)
  assert.match(proxy, /response\.headers\.set\("Content-Security-Policy"/)
})
