import assert from "node:assert/strict"
import { test } from "node:test"
import { tierPricingAPI as api, MarginBlockedError, type TierRelease } from "../src/tier-pricing.ts"

test("tier publication keeps expected revision, admin CSRF and finance reason", async () => {
 const original=globalThis.fetch, calls:{url:string;init?:RequestInit}[]=[]
 globalThis.fetch=async (url,init)=>{calls.push({url:String(url),init});return Response.json(String(url).endsWith("/csrf")?{csrfToken:"tier-csrf"}:{})}
 try {await api.publish({id:"release 1",revision:"7"} as TierRelease,"财务批准") } finally {globalThis.fetch=original}
 const write=calls.find(c=>!c.url.endsWith("/csrf"))!
 assert.equal(write.url,"/api/v1/admin/catalog/tier-releases/release%201/publish")
 assert.deepEqual(JSON.parse(String(write.init?.body)),{expectedRevision:"7",exceptionReason:"财务批准"})
 assert.equal((write.init?.headers as Record<string,string>)["X-CSRF-Token"],"tier-csrf")
})
test("blocked tier publication preserves margin details without retrying", async () => {
 const original=globalThis.fetch;let writes=0
 globalThis.fetch=async url=>{
  if(String(url).endsWith("/csrf"))return Response.json({csrfToken:"csrf"})
  writes++;return Response.json({code:"CATALOG_MARGIN_BLOCKED",details:{tierId:"tier",check:{suggestedCredits:"38",passed:false}}},{status:422})
 }
 try {await assert.rejects(api.publish({id:"r",revision:"2"} as TierRelease),e=>e instanceof MarginBlockedError&&e.check.suggestedCredits==="38"&&e.tierId==="tier")} finally{globalThis.fetch=original}
 assert.equal(writes,1)
})
