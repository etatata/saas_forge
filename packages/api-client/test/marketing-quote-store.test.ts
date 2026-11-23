import assert from "node:assert/strict"
import test from "node:test"
import { AuthError } from "../src/auth.ts"
import { MarketingQuoteStore, type MarketingQuotePort } from "../src/marketing-quote-store.ts"
import type { MarketingQuoteSummary, MarketingTotalQuote } from "../src/marketing-quotes.ts"

const summary = (digest = "a".repeat(64)): MarketingQuoteSummary => ({ videoTaskId: "task", projectRevision: "0", skillVersionId: "version", digest, plan: { aspectRatio: "9:16", resolution: "720p", durationMs: "6000", maxShots: 2, maxKeyframes: 4, maxVoiceCharacters: 0, scriptTierId: "script", keyframeTierId: "image", videoTierId: "video", voiceTierId: null }, includedProcessing: ["local_composition", "uploaded_audio_processing"], regenerationVersion: "1", includedRegenerations: { script: 2, storyboardImage: 1 } })
const quote = (s = summary()): MarketingTotalQuote => ({ quoteId: "total", summary: s, lines: [], estimateCredits: "110", maxCredits: "110", expiresAt: "2026-11-12T12:15:00Z", status: "open" })
const port = (extra: Partial<MarketingQuotePort> = {}): MarketingQuotePort => ({ summary: async () => summary(), create: async () => quote(), confirm: async () => ({ videoTaskId: "task", quoteId: "total", status: "accepted" }), ...extra })

test("summary loading does not quote or charge; only reviewed digest enters a quote action", async () => {
 const digests: string[] = []; let confirmations = 0
 const store = new MarketingQuoteStore("w", "p", "task", port({ create: async (_w, _p, _t, digest) => { digests.push(digest); return quote() }, confirm: async () => { confirmations++; return { videoTaskId: "task", quoteId: "total", status: "accepted" } } }))
 await store.requestQuote(); assert.equal(digests.length, 0)
 await store.loadSummary(); assert.equal(digests.length, 0); await store.confirm(); assert.equal(confirmations, 0)
 await store.requestQuote(); assert.deepEqual(digests, ["a".repeat(64)]); assert.equal(confirmations, 0)
 await store.confirm(); await store.confirm(); assert.equal(confirmations, 1); assert.equal(store.snapshot().receipt?.status, "accepted")
})

test("unknown quote results keep original summary digest and key until restored", async () => {
 const calls: { digest: string; key: string }[] = []; let reads = 0
 const store = new MarketingQuoteStore("w", "p", "task", port({ summary: async () => summary(++reads === 1 ? "a".repeat(64) : "b".repeat(64)), create: async (_w, _p, _t, digest, key) => { calls.push({ digest, key }); if (calls.length === 1) throw new TypeError("response lost"); return quote() } }))
 await store.loadSummary(); await store.requestQuote(); assert.equal(store.snapshot().recovering, "quote")
 await store.loadSummary(); assert.equal(reads, 1)
 await store.requestQuote(); assert.deepEqual(calls[1], calls[0]); assert.equal(store.snapshot().quote?.summary.digest, "a".repeat(64))
})

test("confirmation response loss cannot lead to another quote even after an authentication rejection", async () => {
 const keys: string[] = []; let quotes = 0
 const store = new MarketingQuoteStore("w", "p", "task", port({ create: async () => { quotes++; return quote() }, confirm: async (_w, _p, _t, _q, key) => { keys.push(key); if (keys.length === 1) throw new TypeError("lost"); if (keys.length === 2) throw new AuthError("UNAUTHENTICATED"); return { videoTaskId: "task", quoteId: "total", status: "accepted" } } }))
 await store.loadSummary(); await store.requestQuote(); await store.confirm(); await store.confirm(); await store.loadSummary(); await store.requestQuote()
 assert.equal(quotes, 1); assert.equal(store.snapshot().recovering, "confirmation"); await store.confirm(); assert.equal(new Set(keys).size, 1); assert.equal(store.snapshot().receipt?.status, "accepted")
})

test("a closed supplement restores only its saved confirmation action", async () => {
 let saved: unknown = null
 let reads = 0
 let quotes = 0
 const confirmations: { quoteId: string; key: string }[] = []
 const recovery = () => ({ workspaceId: "w", read: () => saved, write: (value: unknown) => { saved = value }, clear: () => { saved = null } })
 const api = port({
  summary: async () => { reads++; return summary() },
  create: async () => { quotes++; return quote() },
  confirm: async (_w, _p, _t, quoteId, key) => {
   confirmations.push({ quoteId, key })
   if (confirmations.length === 1) throw new TypeError("confirmation response lost")
   return { videoTaskId: "task", quoteId, status: "accepted" }
  },
 })
 const first = new MarketingQuoteStore("w", "p", "task", api, recovery)
 await first.loadSummary()
 await first.requestQuote()
 await first.confirm()
 first.dispose()

 const returned = new MarketingQuoteStore("w", "p", "task", api, recovery, undefined, { confirmationOnly: true })
 await returned.loadSummary()
 await returned.requestQuote()
 assert.equal(returned.snapshot().recovering, "confirmation")
 await returned.confirm()
 assert.equal(returned.snapshot().receipt?.status, "accepted")
 assert.deepEqual(confirmations[1], confirmations[0])

 recovery().clear()
 const anotherTab = new MarketingQuoteStore("w", "p", "task", api, recovery, undefined, { confirmationOnly: true })
 await anotherTab.loadSummary()
 await anotherTab.requestQuote()
 await anotherTab.confirm()
 assert.equal(anotherTab.snapshot().summary, null)
 assert.equal(reads, 1)
 assert.equal(quotes, 1)
 assert.equal(confirmations.length, 2)
})

test("summary conflict can be reviewed again while dispose prevents stale private state returning", async () => {
 let finish: (v: MarketingQuoteSummary) => void = () => {}; let blocked = true
 const store = new MarketingQuoteStore("w", "p", "task", port({ create: async () => { if (blocked) throw new AuthError("CONFLICT"); return quote() } }))
 await store.loadSummary(); await store.requestQuote(); assert.equal(store.snapshot().recovering, ""); assert.equal(store.snapshot().quote, null)
 blocked = false; await store.loadSummary(); await store.requestQuote(); assert.equal(store.snapshot().quote?.maxCredits, "110")
 const other = new MarketingQuoteStore("w", "p", "task", port({ summary: () => new Promise(resolve => { finish = resolve }) }))
 const pending = other.loadSummary(); other.dispose(); finish(summary()); await pending; assert.equal(other.snapshot().summary, null)
})

test("an expired confirmation after an unknown result allows reviewing and quoting again", async () => {
 let confirmations=0;let quotes=0;let reads=0
 const keys:string[]=[]
 const store=new MarketingQuoteStore("w","p","task",port({
  summary:async()=>{reads++;return summary()},
  create:async()=>{quotes++;return quote()},
  confirm:async(_w,_p,_t,_q,key)=>{keys.push(key);confirmations++;if(confirmations===1)throw new TypeError("synthetic request lost before reaching server");throw new AuthError("QUOTE_EXPIRED")},
 }))
 await store.loadSummary();await store.requestQuote();await store.confirm()
 assert.equal(store.snapshot().recovering,"confirmation")
 await store.confirm()
 assert.equal(keys[1],keys[0],"unknown confirmation first retries its original action")
 assert.equal(store.snapshot().recovering,"")
 assert.match(store.snapshot().error,/报价已过期/)
 await store.loadSummary();assert.equal(reads,2);assert.equal(store.snapshot().quote,null)
 await store.requestQuote();assert.equal(quotes,2)
})

test('summary transport errors are safe and project denial clears quotes and notifies the owner',async()=>{
 const unsafe=new MarketingQuoteStore('w','p','task',port({summary:async()=>{throw new Error('PRIVATE_SDK_DETAILS')}}));await unsafe.loadSummary();assert.doesNotMatch(unsafe.snapshot().error,/PRIVATE_SDK_DETAILS/)
 let lost=0;const denied=new MarketingQuoteStore('w','p','task',port({summary:async()=>{throw new AuthError('FORBIDDEN')}}),undefined,()=>{lost++;return true});await denied.loadSummary();assert.equal(lost,1);assert.equal(denied.snapshot().summary,null);assert.equal(denied.snapshot().quote,null)
})
