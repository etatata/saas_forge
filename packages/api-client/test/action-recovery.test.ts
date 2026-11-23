import assert from "node:assert/strict"
import test from "node:test"
import { cacheScope } from "../src/session-boundary.ts"

export function storage() {
  const data = new Map<string, string>()
  return { get length() { return data.size }, key: (n: number) => Array.from(data.keys())[n] ?? null, getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => { data.set(key, value) }, removeItem: (key: string) => { data.delete(key) }, data }
}
async function api() {
  const module = await import("../src/action-recovery.ts").catch(() => null)
  assert.ok(module, "same-tab durable action recovery is not installed")
  return module
}
test("a scoped journal survives recreation and invalidates stale writers on identity or workspace change", async () => {
  const { actionRecovery } = await api(); const disk = storage()
  const scope = cacheScope("merchant", "one", "w")
  const first = actionRecovery(disk, scope, ["request"]); first.write({ key: "original" })
  assert.deepEqual(actionRecovery(disk, scope, ["request"]).read(), { key: "original" })
  const otherTask = actionRecovery(disk, scope, ["quote", "p", "task"]); assert.equal(otherTask.read(), null)
  for (const next of [cacheScope("merchant", "two", "w"), cacheScope("merchant", "two", "other")]) {
    assert.equal(actionRecovery(disk, next, ["request"]).read(), null)
    assert.throws(() => first.write({ key: "late-old-writer" }))
  }
  assert.doesNotMatch(JSON.stringify([...disk.data]), /original|late-old-writer/)
})
test("corrupt, oversized and foreign envelopes fail closed without erasing the original record", async () => {
  const { actionRecovery } = await api(); const disk = storage(); const scope = cacheScope("merchant", "one", "w")
  const journal = actionRecovery(disk, scope, ["request"]); journal.write({ key: "original" })
  const recordKey = [...disk.data.keys()].find(key => key.includes("request"))!
  for (const value of ["{", "x".repeat(5000), JSON.stringify({ version: 1, scope: "foreign", slot: ["request"], data: {} })]) {
    disk.setItem(recordKey, value); assert.throws(() => journal.read()); assert.equal(disk.getItem(recordKey), value)
  }
  assert.throws(() => journal.write({ body: "x".repeat(5000) }))
  assert.throws(() => actionRecovery(disk, cacheScope("admin", "one", "w"), ["request"]))
  assert.throws(() => actionRecovery(disk, cacheScope("merchant", "one"), ["request"]))
})
test("clearing recovery preserves unrelated storage and makes late writes fail", async () => {
  const { actionRecovery, clearActionRecovery } = await api(); const disk = storage(); disk.setItem("unrelated", "keep")
  const journal = actionRecovery(disk, cacheScope("merchant", "one", "w"), ["request"]); journal.write({ key: "original" })
  clearActionRecovery(disk); assert.equal(disk.length, 1); assert.equal(disk.getItem("unrelated"), "keep"); assert.throws(() => journal.write({ key: "late" }))
})

test("a missing or corrupt owner marker cannot silently discard an unresolved action", async () => {
  const { actionRecovery } = await api()
  for (const owner of [null, "broken-owner"]) {
    const disk = storage(); const scope = cacheScope("merchant", "one", "w")
    actionRecovery(disk, scope, ["request"]).write({ key: "original" })
    const ownerKey = [...disk.data.keys()].find(key => key.endsWith(':owner'))!
    if (owner === null) disk.removeItem(ownerKey); else disk.setItem(ownerKey, owner)
    assert.throws(() => actionRecovery(disk, scope, ["request"]))
    assert.match(JSON.stringify([...disk.data]), /original/)
  }
})

test("checking a different workspace clears old actions even when the new page has no submit controls", async () => {
  const module = await api(); assert.equal(typeof module.alignActionRecovery, 'function')
  const disk = storage(); const scope = cacheScope('merchant', 'one', 'w')
  const old = module.actionRecovery(disk, scope, ['request']); old.write({key:'original'})
  module.alignActionRecovery(disk, cacheScope('merchant','one'))
  assert.deepEqual(old.read(), {key:'original'}, 'ordinary return via the spaces page keeps the original locator')
  module.alignActionRecovery(disk, cacheScope('merchant','one','other'))
  assert.throws(()=>old.write({key:'late'})); assert.doesNotMatch(JSON.stringify([...disk.data]), /original/)
})

test('project denial removes only its own recovery locators',async()=>{
 const {actionRecovery,clearProjectActionRecovery}=await api();const disk=storage();const scope=cacheScope('merchant','one','w')
 const request=actionRecovery(disk,scope,['request']);request.write({projectId:'denied'})
 const quote=actionRecovery(disk,scope,['quote','denied','task']);quote.write({key:'private-action'})
 const other=actionRecovery(disk,scope,['quote','allowed','task']);other.write({key:'keep-action'})
 clearProjectActionRecovery(disk,scope,'denied')
 assert.equal(request.read(),null);assert.equal(quote.read(),null);assert.deepEqual(other.read(),{key:'keep-action'})
})

test('unrelated corrupt locators do not prevent clearing a denied project',async()=>{
 const {actionRecovery,clearProjectActionRecovery}=await api();const disk=storage();const scope=cacheScope('merchant','review-corrupt','w')
 const bad=actionRecovery(disk,scope,['quote','other','task']);bad.write({key:'other'})
 const key=[...disk.data.keys()].find(key=>key.includes('other'))!;disk.setItem(key,'{')
 const denied=actionRecovery(disk,scope,['quote','denied','task']);denied.write({key:'must-clear'})
 assert.doesNotThrow(()=>clearProjectActionRecovery(disk,scope,'denied'));assert.equal(denied.read(),null);assert.throws(()=>bad.read())
})
test('failed project cleanup blocks later reads and writes in the uncertain scope',async()=>{
 const {actionRecovery,clearProjectActionRecovery}=await api();const disk=storage();const scope=cacheScope('merchant','review-denied-storage','w')
 const denied=actionRecovery(disk,scope,['quote','denied','task']);denied.write({key:'must-clear'})
 disk.removeItem=()=>{throw new DOMException('blocked','SecurityError')}
 assert.throws(()=>clearProjectActionRecovery(disk,scope,'denied'));assert.throws(()=>denied.read());assert.throws(()=>denied.write({key:'late'}))
})
