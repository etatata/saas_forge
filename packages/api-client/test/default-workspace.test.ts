import assert from "node:assert/strict"
import { test } from "node:test"
import { DefaultWorkspaceStore } from "../src/default-workspace.ts"
import { workspaceAPI, type Workspace } from "../src/workspaces.ts"

function pendingWorkspace() {
  let resolve!: (value: Workspace) => void
  const promise = new Promise<Workspace>(done => { resolve = done })
  return { promise, resolve }
}

const space = (id: string): Workspace => ({ id, name: id, role: "owner", revision: "1", canConfirmFees: true, memberCount: 1, restricted: false })

test("resolution is shared for one verified user; failures can be retried", async () => {
  let calls = 0
  const store = new DefaultWorkspaceStore({ async ensure() { if (++calls === 1) throw Error("offline"); return space("a") }, setDefault: async id => space(id) })
  await assert.rejects(store.resolve("alice"))
  assert.equal(store.snapshot().status, "error")
  const [first, second] = await Promise.all([store.resolve("alice"), store.resolve("alice")])
  assert.equal(first, second)
  assert.equal(await store.resolve("alice"), first)
  assert.equal(calls, 2)
})

test("user change cancels the old request and late data cannot re-enter the cache", async () => {
  const pending = pendingWorkspace()
  const signals: AbortSignal[] = []
  const store = new DefaultWorkspaceStore({ ensure(signal) { signals.push(signal); return signals.length === 1 ? pending.promise : Promise.resolve(space("b")) }, setDefault: async id => space(id) })
  const old = store.resolve("alice")
  await store.resolve("bob")
  assert.equal(signals[0].aborted, true)
  pending.resolve(space("a"))
  await assert.rejects(old, { name: "AbortError" })
  assert.equal(store.snapshot().workspace?.id, "b")
  store.clear()
  assert.equal(store.snapshot().workspace, null)
  await assert.rejects(store.setDefault("a"))
})

test("writing a preference publishes only an accepted change and survives an obsolete ensure", async () => {
  const pending = pendingWorkspace()
  const store = new DefaultWorkspaceStore({ ensure: () => pending.promise, async setDefault(id) { if (id === "denied") throw Error("denied"); return space(id) } })
  const read = store.resolve("alice")
  await store.setDefault("selected")
  pending.resolve(space("previous"))
  await assert.rejects(read, { name: "AbortError" })
  await assert.rejects(store.setDefault("denied"))
  assert.equal((await store.resolve("alice")).id, "selected")
})

test("setting the default workspace uses the user CSRF endpoint and generated request shape", async t => {
  const calls: { url: string; init?: RequestInit }[] = []
  t.mock.method(globalThis, "fetch", async (url: string, init?: RequestInit) => {
    calls.push({ url, init }); return Response.json(calls.length === 1 ? { csrfToken: "fixture" } : space("selected"))
  })
  const signal = new AbortController().signal
  assert.equal((await workspaceAPI.setDefault("selected", signal)).id, "selected")
  assert.deepEqual(calls.map(c => c.url), ["/api/v1/auth/csrf", "/api/v1/workspaces/default"])
  assert.equal(calls[1].init?.method, "POST")
  assert.equal(calls[1].init?.signal, signal)
  assert.equal(new Headers(calls[1].init?.headers).get("X-CSRF-Token"), "fixture")
  assert.deepEqual(JSON.parse(String(calls[1].init?.body)), { workspaceId: "selected" })
})
