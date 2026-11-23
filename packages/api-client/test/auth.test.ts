import assert from "node:assert/strict"
import { test } from "node:test"
import { authRequest } from "../src/auth.ts"

test("write fetches current-domain CSRF, uses only cookies, and never retries credentials", async () => {
 const calls: {url:string,init:RequestInit}[]=[]
 const transport:typeof fetch=async (url,init={})=>{
  calls.push({url:String(url),init})
  return calls.length===1?Response.json({csrfToken:"signed-admin-csrf"}):Response.json({code:"UNAUTHENTICATED"},{status:401})
 }
 await assert.rejects(authRequest("admin","login",{email:"admin@example.test",password:"private-password"},transport))
 assert.equal(calls.length,2)
 assert.equal(calls[0].url,"/api/v1/admin/auth/csrf")
 assert.equal(calls[1].url,"/api/v1/admin/auth/login")
 assert.equal(new Headers(calls[1].init.headers).get("X-CSRF-Token"),"signed-admin-csrf")
 assert.equal(calls[1].init.cache,"no-store")
 assert.equal(calls[1].init.credentials,"same-origin")
 assert.equal(calls[1].init.referrerPolicy,"origin")
})

test("failed CSRF never submits a password",async()=>{
 let n=0
 await assert.rejects(authRequest("merchant","login",{email:"x@example.test",password:"private-password"},async()=>{n++;return new Response(null,{status:503})}))
 assert.equal(n,1)
})
