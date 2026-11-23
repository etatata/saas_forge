import assert from "node:assert/strict"
import test from "node:test"
import { PreferenceSupportStore } from "../src/creative-preference-store.ts"

const version = "11111111-1111-4111-8111-111111111111"
function response(digest = "a".repeat(64), sourceVersion = version) {
  const combination = { aspectRatio: "9:16", duration: "6s", resolution: "720p" }
  return new Response(JSON.stringify({ items: [{ code: "marketing_video", name: "合成营销", versionId: version, workflow: "marketing_video", defaulted: false, available: true, preferenceSupport: { status: "supported", skillVersionId: sourceVersion, digest, combinations: [combination], recommended: combination, sources: [{ capabilityVersionId: "22222222-2222-4222-8222-222222222222", tierVersionId: "33333333-3333-4333-8333-333333333333", constraintDigest: "c".repeat(64) }] } }] }), { headers: { "Content-Type": "application/json" } })
}
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r }); return { promise, resolve } }

test("late support reads cannot replace a newer response or survive disposed workspace context", async t => {
  const fetch = globalThis.fetch
  t.after(() => { globalThis.fetch = fetch })
  const first = deferred<Response>()
  let calls = 0
  globalThis.fetch = async (_url, options) => { assert.equal(options?.method, "GET"); return ++calls === 1 ? first.promise : response("b".repeat(64)) }
  const store = new PreferenceSupportStore("space-a", version)
  const old = store.start()
  await store.load()
  assert.equal(store.snapshot().support?.digest, "b".repeat(64))
  store.dispose()
  first.resolve(response())
  await old
  assert.equal(store.snapshot().support, null)
  assert.equal(store.snapshot().loading, false)
})

test("failed reads revoke usable support and a changed version needs explicit recheck", async t => {
  const fetch = globalThis.fetch
  t.after(() => { globalThis.fetch = fetch })
  let mode: "initial" | "failure" | "changed" = "initial"
  globalThis.fetch = async () => { if (mode === "failure") throw Error("synthetic transport error"); return response(mode === "changed" ? "b".repeat(64) : "a".repeat(64)) }
  const store = new PreferenceSupportStore("space-a", version)
  await store.start("a".repeat(64))
  assert.equal(store.snapshot().versionChanged, false)
  mode = "failure"
  await store.load()
  assert.equal(store.snapshot().support, null)
  assert.notEqual(store.snapshot().error, "")
  mode = "changed"
  await store.load()
  assert.equal(store.snapshot().versionChanged, true)
  store.acknowledgeVersion()
  assert.equal(store.snapshot().versionChanged, false)
  store.dispose()
})

test("exact skill lookup never adopts a returned different source or silently falls back", async t => {
  const fetch = globalThis.fetch
  t.after(() => { globalThis.fetch = fetch })
  let url = ""
  globalThis.fetch = async value => { url = String(value); return response("a".repeat(64), "99999999-9999-4999-8999-999999999999") }
  const store = new PreferenceSupportStore("space-a", version)
  await store.start()
  assert.match(url, /skillVersionId=11111111-1111-4111-8111-111111111111/)
  assert.equal(store.snapshot().support, null)
  assert.notEqual(store.snapshot().error, "")
  store.dispose()
})

test("confirmed lost workspace access clears support and locks candidate actions", async t => {
  const fetch = globalThis.fetch
  t.after(() => { globalThis.fetch = fetch })
  let denied = false
  globalThis.fetch = async () => denied ? new Response(JSON.stringify({ code: "FORBIDDEN" }), { status: 403, headers: { "Content-Type": "application/json" } }) : response()
  const store = new PreferenceSupportStore("space-a", version)
  await store.start()
  denied = true
  await store.load()
  assert.equal(store.snapshot().accessLost, true)
  assert.equal(store.snapshot().support, null)
  store.dispose()
})

test("production profile options belong to the exact loaded skill and disappear on failed reads", async t => {
  const original=globalThis.fetch
  t.after(()=>{globalThis.fetch=original})
  const profile={key:"product-still",name:"合成静物规范",visual:"product-still-v1",motion:"slow-push-v1",captions:"noto-cjk-v1",audio:"uploaded-narration-v1",rhythm:"marketing-steady-v1",quality:"marketing-facts-v1"}
  let fail=false
  globalThis.fetch=async()=>{
    if(fail)throw Error("synthetic read failure")
    const body=await response().json();body.items[0].productionProfiles=[profile]
    return Response.json(body)
  }
  const store=new PreferenceSupportStore("space-a",version)
  await store.start()
  assert.deepEqual((store.snapshot() as unknown as {productionProfiles?:unknown[]}).productionProfiles,[profile])
  assert.equal(store.snapshot().support?.skillVersionId,version)
  fail=true;await store.load()
  assert.equal((store.snapshot() as unknown as {productionProfiles?:unknown[]}).productionProfiles,undefined)
  store.dispose()
})
