import assert from "node:assert/strict"
import { test } from "node:test"
import { apiRewrites } from "../lib/api-proxy.ts"

test("each host rewrites only to its own backend and preserves contract paths", () => {
 const rules = apiRewrites({ MERCHANT_ORIGIN: "https://shop.test", ADMIN_ORIGIN: "https://admin.test", MERCHANT_BACKEND_URL: "http://merchant-api:8080", ADMIN_BACKEND_URL: "http://admin-api:8081" })
 assert.deepEqual(rules, [
  { source:"/api/v1/auth/:path*",has:[{type:"host",value:"shop.test"}],destination:"http://merchant-api:8080/api/v1/auth/:path*" },
  { source:"/api/v1/workspaces",has:[{type:"host",value:"shop.test"}],destination:"http://merchant-api:8080/api/v1/workspaces" },
  { source:"/api/v1/workspaces/:path*",has:[{type:"host",value:"shop.test"}],destination:"http://merchant-api:8080/api/v1/workspaces/:path*" },
  { source:"/api/v1/admin/:path*",has:[{type:"host",value:"admin.test"}],destination:"http://admin-api:8081/api/v1/admin/:path*" },
 ])
})
test("invalid or shared upstreams and legacy mixed target fail closed", () => {
 for (const env of [
  {BACKEND_URL:"http://old-api:8080"},
  {MERCHANT_BACKEND_URL:"http://same:8080",ADMIN_BACKEND_URL:"http://same:8080/"},
  {ADMIN_BACKEND_URL:"http://user:password@admin-api:8081"},
  {ADMIN_BACKEND_URL:"http://admin-api:8081/path"},
  {ADMIN_BACKEND_URL:"http://admin-api:8081?secret=x"},
  {ADMIN_BACKEND_URL:"ftp://admin-api:8081"},
  {ADMIN_BACKEND_URL:""},
 ]) assert.throws(()=>apiRewrites(env))
 const rules=apiRewrites({})
 assert.equal(rules[0].destination,"http://127.0.0.1:8080/api/v1/auth/:path*")
 assert.equal(rules[3].destination,"http://127.0.0.1:8081/api/v1/admin/:path*")
})
