import assert from "node:assert/strict"
import { test } from "node:test"
import { registerInvited, registerPublic } from "../src/registration.ts"
test("registration sends invitation in a protected body and keeps caller retry key",async()=>{
 const writes:RequestInit[]=[]
 const transport:typeof fetch=async (url,init={})=>{
  if(String(url)==="/api/v1/auth/csrf")return Response.json({csrfToken:"signed-user-token"})
  assert.equal(String(url),"/api/v1/auth/register");writes.push(init)
  return writes.length===1?new Response(null,{status:503}):Response.json({userId:"00000000-0000-0000-0000-000000000001",workspaceId:"00000000-0000-0000-0000-000000000002",eligibilityEventId:"00000000-0000-0000-0000-000000000003",initialAllowance:"not_configured"},{status:201})
 }
 const input={email:"invited@example.test",password:"a-local-test-passphrase",token:"fixture-invitation-body-only"}
 await assert.rejects(registerInvited(input,"same-retry-key",transport))
 const result=await registerInvited(input,"same-retry-key",transport)
 assert.equal(result.initialAllowance,"not_configured");assert.equal(writes.length,2)
 for(const call of writes){const headers=new Headers(call.headers);assert.equal(headers.get("Idempotency-Key"),"same-retry-key");assert.equal(headers.get("X-CSRF-Token"),"signed-user-token");assert.deepEqual(JSON.parse(String(call.body)),input);assert.equal(call.credentials,"same-origin");assert.equal(call.cache,"no-store")}
})

test("public registration uses the same protected retry contract", async () => {
  const writes: RequestInit[] = []
  const transport: typeof fetch = async (url, init = {}) => {
    if (String(url) === "/api/v1/auth/csrf") return Response.json({ csrfToken: "signed-user-token" })
    assert.equal(String(url), "/api/v1/auth/register")
    writes.push(init)
    return Response.json({ id: "user-1", email: "public@example.test", status: "created", verificationRequired: true }, { status: 201 })
  }
  const input = { email: "public@example.test", password: "a-local-test-passphrase" }
  const result = await registerPublic(input, "public-retry-key", transport)
  assert.equal(result.status, "created")
  assert.equal(writes.length, 1)
  const headers = new Headers(writes[0].headers)
  assert.equal(headers.get("Idempotency-Key"), "public-retry-key")
  assert.equal(headers.get("X-CSRF-Token"), "signed-user-token")
  assert.deepEqual(JSON.parse(String(writes[0].body)), input)
})
