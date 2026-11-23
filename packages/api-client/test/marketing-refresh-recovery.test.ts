import assert from "node:assert/strict"
import test from "node:test"
import { AuthError } from "../src/auth.ts"
import { MarketingRequestStore, type MarketingRequestPort } from "../src/marketing-request-store.ts"
import { MarketingQuoteStore, type MarketingQuotePort } from "../src/marketing-quote-store.ts"
import type { MarketingQuoteSummary, MarketingTotalQuote } from "../src/marketing-quotes.ts"

// The durable seam survives Store disposal just as same-tab sessionStorage does.
function durable(workspaceId = "w") {
  let data: unknown = null
  const journal = { workspaceId, read: () => structuredClone(data), write: (value: unknown) => { data = structuredClone(value) }, clear: () => { data = null } }
  return { journal, factory: () => journal, value: () => data }
}
const source = { draftId: "main", revision: "1", licenseRegion: "CN" }
const receipt = { workspaceId: "w", projectRef: "p", requestId: "request", videoTaskId: "task", projectRevision: "0", licenseRegion: "CN", kind: "single" as const, status: "awaiting_confirmation" as const, createdAt: "2026-11-12T00:00:00Z" }
const projects: MarketingRequestPort["projects"] = async () => ({ items: [{ id: "p", name: "项目", revision: "0", confirmationRequired: false, requiredConfirmations: [], selections: [] }], nextCursor: null })
const summary = (digest = "a".repeat(64)): MarketingQuoteSummary => ({ videoTaskId: "task", projectRevision: "0", skillVersionId: "version", digest, plan: { aspectRatio: "9:16", resolution: "720p", durationMs: "6000", maxShots: 2, maxKeyframes: 4, maxVoiceCharacters: 0, scriptTierId: "script", keyframeTierId: "image", videoTierId: "video", voiceTierId: null }, includedProcessing: ["local_composition", "uploaded_audio_processing"], regenerationVersion: "1", includedRegenerations: { script: 2 } })
const quote = (s = summary()): MarketingTotalQuote => ({ quoteId: "total", summary: s, lines: [], estimateCredits: "110", maxCredits: "110", expiresAt: "2026-11-12T12:15:00Z", status: "open" })
const quotePort = (extra: Partial<MarketingQuotePort> = {}): MarketingQuotePort => ({ summary: async () => summary(), create: async () => quote(), confirm: async () => ({ videoTaskId: "task", quoteId: "total", status: "accepted" }), ...extra })

test("sending survives response loss and Store recreation with the original source and key", async () => {
  const recovery = durable(); const calls: unknown[] = []; const tasks = new Set<string>()
  const port: MarketingRequestPort = { projects, submit: async (w, p, input, key) => { calls.push({ w, p, input, key }); tasks.add(key); if (calls.length === 1) throw new TypeError("response lost after commit"); return receipt } }
  const first = new MarketingRequestStore("w", port, recovery.factory)
  await first.loadProjects(); first.selectProject("p"); await first.send(source); first.dispose()
  const returned = new MarketingRequestStore("w", port, recovery.factory)
  await returned.loadProjects()
  assert.equal(returned.snapshot().recovering, true, "returning must restore the original uncertain action")
  assert.equal(calls.length, 1, "mounting must never POST")
  await returned.send({ ...source, revision: "2", licenseRegion: "US" })
  assert.deepEqual(calls[1], calls[0]); assert.equal(tasks.size, 1)
  assert.equal(returned.snapshot().receipt?.videoTaskId, "task")
  assert.equal(returned.snapshot().sourceRevision, "1"); assert.equal(returned.snapshot().sourceLicenseRegion, "CN")
})

test("leaving during sending persists before the POST and ignores a late old response", async () => {
  const recovery = durable(); let finish!: (value: typeof receipt) => void; const keys: string[] = []
  const port: MarketingRequestPort = { projects, submit: async (_w, _p, _input, key) => { keys.push(key); return keys.length === 1 ? new Promise(resolve => { finish = resolve }) : receipt } }
  const first = new MarketingRequestStore("w", port, recovery.factory)
  await first.loadProjects(); first.selectProject("p"); const sending = first.send(source)
  assert.ok(recovery.value(), "the action must be durable before transport starts")
  first.dispose()
  const returned = new MarketingRequestStore("w", port, recovery.factory); await returned.loadProjects(); await returned.send(null)
  const saved = structuredClone(recovery.value()); finish(receipt); await sending
  assert.deepEqual(recovery.value(), saved); assert.deepEqual(keys, [keys[0], keys[0]])
})

test("known sending receipts are reacquired on return so the original quote entry stays discoverable", async () => {
  const recovery = durable(); const keys: string[] = []
  const port: MarketingRequestPort = { projects, submit: async (_w, _p, _input, key) => { keys.push(key); return receipt } }
  const first = new MarketingRequestStore("w", port, recovery.factory); await first.loadProjects(); first.selectProject("p"); await first.send(source); first.dispose()
  const returned = new MarketingRequestStore("w", port, recovery.factory); await returned.loadProjects(); await returned.send(null)
  assert.equal(returned.snapshot().receipt?.videoTaskId, "task"); assert.deepEqual(keys, [keys[0], keys[0]])
})

test("unknown quote restores its reviewed digest and creation key without fetching a newer summary", async () => {
  const recovery = durable(); const calls: unknown[] = []; let reads = 0
  const port = quotePort({ summary: async () => summary(++reads === 1 ? "a".repeat(64) : "b".repeat(64)), create: async (w, p, t, digest, key) => { calls.push({ w, p, t, digest, key }); if (calls.length === 1) throw new TypeError("quote response lost"); return quote() } })
  const first = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await first.loadSummary(); await first.requestQuote(); first.dispose()
  const returned = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await returned.loadSummary()
  assert.equal(returned.snapshot().recovering, "quote"); assert.equal(reads, 1); assert.equal(calls.length, 1)
  await returned.confirm(); assert.equal(calls.length, 1)
  await returned.requestQuote(); assert.deepEqual(calls[1], calls[0]); assert.equal(returned.snapshot().quote?.quoteId, "total")
})

for (const code of ["QUOTE_EXPIRED", "CONFLICT"] as const) {
  test(`an authoritative ${code} for a lost quote creation allows review again on the same task`, async () => {
    const recovery = durable()
    const oldDigest = "a".repeat(64), newDigest = "b".repeat(64)
    const calls: { taskId: string; digest: string; key: string }[] = []
    const port = quotePort({
      summary: async () => summary(calls.length ? newDigest : oldDigest),
      create: async (_workspace, _project, taskId, digest, key) => {
        calls.push({ taskId, digest, key })
        if (calls.length === 1) throw new TypeError("request lost before quote creation")
        if (calls.length === 2) throw new AuthError(code)
        return quote(summary(digest))
      },
    })
    const first = new MarketingQuoteStore("w", "p", "task", port, recovery.factory)
    await first.loadSummary(); await first.requestQuote(); first.dispose()
    const returned = new MarketingQuoteStore("w", "p", "task", port, recovery.factory)
    await returned.loadSummary(); await returned.requestQuote()
    assert.deepEqual(calls[1], calls[0])
    assert.equal(returned.snapshot().recovering, "")
    assert.equal(recovery.value(), null)
    await returned.loadSummary(); await returned.requestQuote()
    assert.equal(returned.snapshot().quote?.summary.digest, newDigest)
    assert.equal(calls[2].taskId, "task")
    assert.notEqual(calls[2].key, calls[0].key)
  })
}

test("lost confirmation restores only the original confirmation even after an auth rejection", async () => {
  const recovery = durable(); const calls: unknown[] = []; let quotes = 0; const reservations = new Set<string>()
  const port = quotePort({ create: async () => { quotes++; return quote() }, confirm: async (w, p, t, q, key) => { calls.push({ w, p, t, q, key }); reservations.add(key); if (calls.length === 1) throw new TypeError("confirmation response lost after commit"); if (calls.length === 2) throw new AuthError("UNAUTHENTICATED"); return { videoTaskId: "task", quoteId: "total", status: "accepted" } } })
  const first = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await first.loadSummary(); await first.requestQuote(); await first.confirm(); first.dispose()
  const returned = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await returned.loadSummary(); await returned.requestQuote()
  assert.equal(returned.snapshot().recovering, "confirmation"); assert.equal(quotes, 1); assert.equal(calls.length, 1)
  await returned.confirm(); assert.equal(returned.snapshot().recovering, "confirmation"); await returned.confirm()
  assert.deepEqual(calls, [calls[0], calls[0], calls[0]]); assert.equal(reservations.size, 1); assert.equal(returned.snapshot().receipt?.status, "accepted")
})

test("known quote and confirmation successes still replay their original action after return", async () => {
  const recovery = durable(); const creations: string[] = []; const confirmations: string[] = []
  const port = quotePort({ create: async (_w, _p, _t, _d, key) => { creations.push(key); return quote() }, confirm: async (_w, _p, _t, _q, key) => { confirmations.push(key); return { videoTaskId: "task", quoteId: "total", status: "accepted" } } })
  let store = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await store.loadSummary(); await store.requestQuote(); store.dispose()
  store = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await store.loadSummary(); await store.requestQuote(); await store.confirm(); store.dispose()
  store = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await store.loadSummary(); await store.confirm()
  assert.deepEqual(creations, [creations[0], creations[0]]); assert.deepEqual(confirmations, [confirmations[0], confirmations[0]])
})

for (const failure of ["read", "write", "corrupt", "scope"] as const) {
  test(`unavailable or invalid recovery storage blocks new sending, quotes and confirmations (${failure})`, async () => {
    const recovery = durable(failure === "scope" ? "other" : "w"); let posts = 0
    if (failure === "read") recovery.journal.read = () => { throw new Error("denied") }
    if (failure === "write") recovery.journal.write = () => { throw new Error("quota") }
    if (failure === "corrupt") recovery.journal.write({ invalid: "record" })
    const sending = new MarketingRequestStore("w", { projects, submit: async () => { posts++; return receipt } }, recovery.factory)
    await sending.loadProjects(); sending.selectProject("p"); await sending.send(source)
    const quoting = new MarketingQuoteStore("w", "p", "task", quotePort({ create: async () => { posts++; return quote() }, confirm: async () => { posts++; return { videoTaskId: "task", quoteId: "total", status: "accepted" } } }), recovery.factory)
    await quoting.loadSummary(); await quoting.requestQuote(); await quoting.confirm()
    assert.equal(posts, 0); assert.equal(sending.snapshot().recoveryBlocked, true); assert.equal(quoting.snapshot().recoveryBlocked, true)
  })
}

test("a corrupt sending locator with a numeric revision cannot be coerced into a new POST", async () => {
  const recovery = durable(); let posts = 0
  recovery.journal.write({ kind: "request", projectId: "p", key: "original", input: { ...source, revision: 1 } })
  const store = new MarketingRequestStore("w", { projects, submit: async () => { posts++; return receipt } }, recovery.factory)
  await store.loadProjects(); await store.send(source)
  assert.equal(posts, 0); assert.equal(store.snapshot().recoveryBlocked, true)
})

test("quote locators cannot be replayed against another project or task", async () => {
  for (const target of [{ projectId: "other", taskId: "task" }, { projectId: "p", taskId: "other" }]) {
    const recovery = durable(); let posts = 0
    recovery.journal.write({ kind: "confirmation", key: "original", digest: "a".repeat(64), quoteId: "total", ...target })
    const store = new MarketingQuoteStore("w", "p", "task", quotePort({ confirm: async () => { posts++; return { videoTaskId: "task", quoteId: "total", status: "accepted" } } }), recovery.factory)
    await store.loadSummary(); await store.confirm(); assert.equal(posts, 0); assert.equal(store.snapshot().recoveryBlocked, true)
  }
})

test("leaving during quote creation or confirmation preserves the key before any response", async () => {
  for (const stage of ["quote", "confirmation"] as const) {
    const recovery = durable(); let finish!: (value: never) => void; const keys: string[] = []
    const port = quotePort({
      create: async (_w, _p, _t, _d, key) => { if (stage !== "quote") return quote(); keys.push(key); return keys.length === 1 ? new Promise(resolve => { finish = resolve }) : quote() },
      confirm: async (_w, _p, _t, _q, key) => { keys.push(key); return keys.length === 1 ? new Promise(resolve => { finish = resolve }) : { videoTaskId: "task", quoteId: "total", status: "accepted" } },
    })
    const first = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await first.loadSummary()
    if (stage === "confirmation") await first.requestQuote()
    const pending = stage === "quote" ? first.requestQuote() : first.confirm()
    assert.ok(recovery.value()); first.dispose()
    const returned = new MarketingQuoteStore("w", "p", "task", port, recovery.factory); await returned.loadSummary()
    assert.equal(returned.snapshot().recovering, stage)
    if (stage === "quote") await returned.requestQuote(); else await returned.confirm()
    const saved = structuredClone(recovery.value()); finish((stage === "quote" ? quote() : { videoTaskId: "task", quoteId: "total", status: "accepted" }) as never); await pending
    assert.deepEqual(keys, [keys[0], keys[0]]); assert.deepEqual(recovery.value(), saved)
  }
})

test("an expired restored confirmation permits a fresh reviewed quote only after the original result is resolved", async () => {
  const recovery = durable(); const original = { kind: "confirmation", key: "old-confirmation", digest: "a".repeat(64), quoteId: "total", projectId: "p", taskId: "task" }
  recovery.journal.write(original); let creates = 0
  const store = new MarketingQuoteStore("w", "p", "task", quotePort({ create: async () => { creates++; return quote() }, confirm: async (_w, _p, _t, q, key) => { assert.equal(q, "total"); assert.equal(key, original.key); throw new AuthError("QUOTE_EXPIRED") } }), recovery.factory)
  await store.loadSummary(); await store.requestQuote(); assert.equal(creates, 0)
  await store.confirm(); assert.equal(store.snapshot().recovering, ""); assert.equal(recovery.value(), null)
  await store.loadSummary(); await store.requestQuote(); assert.equal(creates, 1)
})
