import assert from "node:assert/strict"
import test from "node:test"
import { AuthError } from "../src/auth.ts"
import type { ActionRecovery } from "../src/action-recovery.ts"
import { WaitRecoveryStore } from "../src/wait-recovery-store.ts"
import type { WaitRecoveryPort } from "../src/marketing-quotes.ts"

const task = "11111111-1111-4111-8111-111111111111"
const other = "22222222-2222-4222-8222-222222222222"
const event = "33333333-3333-4333-8333-333333333333"
const quoteId = `wait-recovery-${"a".repeat(64)}`
const expiresAt = "2026-11-18T14:00:00Z"
const quote = { quoteId, expiresAt, maxCredits: "30", status: "open" as const }
const offer = { videoTaskId: task, expiryEventId: event, projectRevision: "7", capability: "video.image_to_video" as const, quantity: "3", unit: "second" as const }
const receipt = { quoteId, videoTaskId: task, status: "accepted" as const }
const candidate = { videoTaskId: task, expiredAt: expiresAt }

function port(patch: Partial<WaitRecoveryPort> = {}): WaitRecoveryPort {
  return { list: async () => ({ items: [candidate], nextCursor: null }), offer: async () => offer, create: async () => quote, confirm: async () => receipt, ...patch }
}

function recovery(): ActionRecovery {
  let value: unknown = null
  return { workspaceId: "workspace", read: () => value, write: next => { value = next }, clear: () => { value = null } }
}

test("project discovery and review keep the two explicit writes separate", async () => {
  const writes: unknown[] = []
  const journal = recovery()
  const store = new WaitRecoveryStore("workspace", "project", () => journal, port({
    create: async (_wid, _pid, id, input, key) => { writes.push([id, input, key]); return quote },
    confirm: async (_wid, _pid, id, q, key) => { writes.push([id, q, key]); return receipt },
  }))
  await store.activate()
  await store.choose(other)
  assert.equal(store.snapshot().offer, null)
  await store.choose(task)
  await store.confirm()
  assert.deepEqual(writes, [])
  await store.requestQuote()
  assert.deepEqual(writes, [[task, { expiryEventId: event, projectRevision: "7" }, (journal.read() as { key: string }).key]])
  assert.equal(store.snapshot().quote?.maxCredits, "30")
  await store.confirm()
  assert.equal(writes.length, 2)
  assert.equal(store.snapshot().receipt?.videoTaskId, task)
  assert.deepEqual(store.snapshot().items, [])
  assert.equal(journal.read(), null)
})

test("task status opens an exact offer beyond the current discovery page and preserves another quote", async () => {
  const requested: string[] = []
  const journal = recovery()
  const store = new WaitRecoveryStore("workspace", "project", () => journal, port({
    offer: async (_wid, _pid, id) => {
      requested.push(id)
      return { ...offer, videoTaskId: id }
    },
  }))
  await store.activate()
  await store.choose(other, "task_status")
  assert.deepEqual(requested, [other])
  assert.equal(store.snapshot().offer?.videoTaskId, other)
  assert.equal(journal.read(), null)
  await store.requestQuote()
  const original = journal.read()
  assert.ok(original)
  await store.choose(task, "task_status")
  assert.deepEqual(requested, [other])
  assert.equal(journal.read(), original)
  assert.equal(store.snapshot().quote?.quoteId, quoteId)
})

test("a lost confirmation can be replayed after reload even when discovery no longer lists the task", async () => {
  const journal = recovery()
  const keys: string[] = []
  const api = port({
    list: async () => ({ items: keys.length ? [] : [candidate], nextCursor: null }),
    confirm: async (_wid, _pid, id, q, key) => {
      assert.equal(id, task)
      assert.equal(q, quoteId)
      keys.push(key)
      if (keys.length === 1) throw new TypeError("network unavailable")
      return receipt
    },
  })
  const first = new WaitRecoveryStore("workspace", "project", () => journal, api)
  await first.activate()
  await first.choose(task)
  await first.requestQuote()
  await first.confirm()
  first.dispose()
  const next = new WaitRecoveryStore("workspace", "project", () => journal, api)
  await next.activate()
  assert.deepEqual(next.snapshot().items, [])
  assert.equal(next.snapshot().recovering, "confirmation")
  await next.requestQuote()
  assert.equal(keys.length, 1)
  await next.retry()
  assert.deepEqual(keys, [keys[0], keys[0]])
  assert.deepEqual(next.snapshot().receipt, receipt)
})

test("an unknown quote keeps the same expiry and action key across page recreation", async () => {
  const journal = recovery()
  const attempts: unknown[] = []
  const api = port({ offer: async () => ({ ...offer, storyboardRevision: "4" }), create: async (_workspace, _project, taskId, input, key) => {
    assert.equal(input.storyboardRevision, "4")
    attempts.push({ taskId, input, key })
    if (attempts.length === 1) throw new TypeError("response interrupted")
    return quote
  } })
  const first = new WaitRecoveryStore("workspace", "project", () => journal, api)
  await first.activate()
  await first.choose(task)
  await first.requestQuote()
  first.dispose()
  const next = new WaitRecoveryStore("workspace", "project", () => journal, api)
  await next.activate()
  assert.equal(next.snapshot().recovering, "quote")
  assert.equal(attempts.length, 1)
  await next.retry()
  assert.deepEqual(attempts, [attempts[0], attempts[0]])
  assert.deepEqual(next.snapshot().quote, quote)
})

test("known expiry permits a fresh review while late responses stay outside the disposed scope", async () => {
  const journal = recovery()
  const store = new WaitRecoveryStore("workspace", "project", () => journal, port({ confirm: async () => { throw new AuthError("QUOTE_EXPIRED") } }))
  await store.activate()
  await store.choose(task)
  await store.requestQuote()
  await store.confirm()
  assert.equal(store.snapshot().recovering, "")
  assert.equal(store.snapshot().quote, null)
  assert.equal(journal.read(), null)
  assert.match(store.snapshot().error, /过期/)

  let resolve!: (result: Awaited<ReturnType<WaitRecoveryPort["offer"]>>) => void
  const late = new WaitRecoveryStore("workspace", "project", recovery, port({ offer: () => new Promise(value => { resolve = value }) }))
  await late.activate()
  const read = late.choose(task)
  late.dispose()
  resolve(offer)
  await read
  assert.equal(late.snapshot().offer, null)
})

test("a denied member fee confirmation keeps the reviewed quote and clears the recovery action", async () => {
  const journal = recovery()
  const store = new WaitRecoveryStore("workspace", "project", () => journal, port({
    confirm: async () => { throw new AuthError("MEMBER_FEE_LIMIT") },
  }))
  await store.activate()
  await store.choose(task)
  await store.requestQuote()
  await store.confirm()
  assert.equal(store.snapshot().recovering, "")
  assert.deepEqual(store.snapshot().quote, quote)
  assert.equal(journal.read(), null)
  assert.match(store.snapshot().error, /所有者或管理员/)
  store.dismiss()
  assert.equal(store.snapshot().taskId, "")
})

test("storage failure and a wrong-workspace locator close the write path", async () => {
  let writes = 0
  const journal = recovery()
  journal.write = () => { throw new Error("storage blocked") }
  const api = port({ create: async () => { writes++; return quote } })
  const denied = new WaitRecoveryStore("another-workspace", "project", () => journal, api)
  await denied.activate()
  assert.equal(denied.snapshot().recoveryBlocked, true)
  const store = new WaitRecoveryStore("workspace", "project", () => journal, api)
  await store.activate()
  await store.choose(task)
  await store.requestQuote()
  assert.equal(store.snapshot().recoveryBlocked, true)
  assert.equal(writes, 0)
})

test("role loss clears private recovery facts and preserves only an already sent confirmation locator", async () => {
  const read = new WaitRecoveryStore("workspace", "project", recovery, port({ offer: async () => { throw new AuthError("FORBIDDEN") } }))
  await read.activate()
  await read.choose(task)
  assert.deepEqual(read.snapshot().items, [])
  assert.equal(read.snapshot().taskId, "")

  const journal = recovery()
  const keys: string[] = []
  const denyAfterWrite = new WaitRecoveryStore("workspace", "project", () => journal, port({
    confirm: async (_workspace, _project, _task, _quote, key) => {
      keys.push(key)
      if (keys.length === 1) throw new AuthError("FORBIDDEN")
      return receipt
    },
  }))
  await denyAfterWrite.activate()
  await denyAfterWrite.choose(task)
  await denyAfterWrite.requestQuote()
  await denyAfterWrite.confirm()
  const state = denyAfterWrite.snapshot()
  assert.deepEqual([state.taskId, state.items, state.offer, state.quote], ["", [], null, null])
  assert.equal(state.recovering, "confirmation")
  await denyAfterWrite.retry()
  assert.deepEqual(keys, [keys[0], keys[0]])
  assert.deepEqual(denyAfterWrite.snapshot().receipt, receipt)
})
