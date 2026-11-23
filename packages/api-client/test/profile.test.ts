import assert from "node:assert/strict"
import{test}from"node:test"
import{uploadPersonalAvatar}from"../src/profile.ts"
test("avatar writes bind current revision and CSRF without JSON encoding or retries",async()=>{
 const file=new Blob(["png-test"],{type:"image/png"});const calls:Array<{path:string,init?:RequestInit}>=[]
 const transport:typeof fetch=async(path,init)=>{calls.push({path:String(path),init});return calls.length===1?Response.json({csrfToken:"site-token"}):Response.json({code:"CONFLICT"},{status:409})}
 await assert.rejects(uploadPersonalAvatar(file,"7",undefined,transport),/内容已发生变化/);assert.equal(calls.length,2);assert.equal(calls[1].init?.body,file);assert.equal(calls[1].init?.credentials,"same-origin");assert.equal(calls[1].init?.cache,"no-store");const headers=new Headers(calls[1].init?.headers);assert.equal(headers.get("X-CSRF-Token"),"site-token");assert.equal(headers.get("X-Profile-Revision"),"7")
})
