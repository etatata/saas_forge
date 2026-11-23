import test from "node:test"
import assert from "node:assert/strict"
import { MaterialsStore, type MaterialsAPI } from "../src/materials-store.ts"
import type { MaterialUpload } from "../src/materials.ts"
import { AuthError } from "../src/auth.ts"

function item(id = "a", state: MaterialUpload["state"] = "ready"): MaterialUpload {
  return { id, name: `${id}.png`, workspaceId: "space", fileId: "file", versionId: "version", organizationRevision: "0", folderId: null, state, expiresAt: "2026-11-08T12:00:00Z", sha256: null, byteSize: 12, media: { kind: "image", contentType: "image/png", streams: 1 }, failureCode: state === "rejected" ? "MEDIA_INVALID" : null, usableForGeneration: false, tags: [] }
}
function fixture() {
  let current = item()
  const api: MaterialsAPI = {
    async list() { return { items: [current], nextCursor: null } }, async folders() { return [] },
    async organize(_wid, upload, folder, tags) {
      if (upload.organizationRevision !== current.organizationRevision) throw new AuthError("CONFLICT")
      current = { ...current, organizationRevision: String(Number(current.organizationRevision) + 1), folderId: folder, tags }
      return current
    }, async upload() { return current }, async retry(_wid, upload) { return { ...upload, state: "ready", failureCode: null } },
    async select() { return current }, async createFolder(_wid, name) { return { id: "folder", name } },
  }
  return { api, current: () => current }
}
test("editing tags twice uses the returned organization revision", async () => {
  const { api, current } = fixture(); const store = new MaterialsStore("space", api)
  await store.load({}); store.select("a"); await store.organize("folder", ["首轮"])
  store.select("a"); await store.organize("folder", ["第二轮"])
  assert.deepEqual(current().tags, ["第二轮"])
  assert.equal(store.snapshot().items[0].organizationRevision, "2")
  assert.equal(store.snapshot().error, "")
})
test("partial uploads preserve individual failures and successful rows after refresh", async () => {
  const { api } = fixture()
  api.upload = async (_wid, file) => { if (file.name === "bad.png") throw new Error("网络中断"); return item("good") }
  const store = new MaterialsStore("space", api); await store.load({})
  await store.upload([new File(["a"], "good.png"), new File(["b"], "bad.png")])
  assert.equal(store.snapshot().outcomes.length, 2)
  assert.equal(store.snapshot().outcomes[0].status, "success")
  assert.equal(store.snapshot().outcomes[1].status, "error")
  assert.equal(store.snapshot().outcomes[1].name, "bad.png")
  await store.load({})
  assert.equal(store.snapshot().outcomes[1].status, "error")
})
test("retrying a failed upload retains its original idempotency intent", async () => {
  const { api } = fixture(); const keys: string[] = []; let failed = true
  api.upload = async (_wid, _file, key) => { keys.push(key); if (failed) { failed = false; throw new Error("response lost") }; return item("restored") }
  const store = new MaterialsStore("space", api)
  await store.upload([new File(["x"], "retry.png")]); const id = store.snapshot().outcomes[0].id
  await store.retryUpload(id)
  assert.equal(keys.length, 2); assert.equal(keys[0], keys[1])
  assert.equal(store.snapshot().outcomes[0].status, "success")
})
test("a late search response cannot replace a newer filter result", async () => {
  const { api } = fixture(); let release: (value: { items: MaterialUpload[]; nextCursor: null }) => void = () => {}
  api.list = async (_wid, query) => query.q === "old" ? new Promise(resolve => { release = resolve }) : { items: [item("new")], nextCursor: null }
  const store = new MaterialsStore("space", api); const pending = store.load({ q: "old" }); await store.load({ q: "new" })
  release({ items: [item("old")], nextCursor: null }); await pending
  assert.equal(store.snapshot().items[0].id, "new")
})
test("revoked access clears media and prevents a late mutation from restoring it", async () => {
  const { api } = fixture(); let release: (value: MaterialUpload) => void = () => {}
  api.organize = async () => new Promise(resolve => { release = resolve })
  const store = new MaterialsStore("space", api); await store.load({}); store.select("a")
  const pending = store.organize(null, ["secret"])
  api.list = async () => { throw new AuthError("NOT_FOUND") }; await store.load({})
  release(item()); await pending
  assert.deepEqual(store.snapshot().items, []); assert.deepEqual(store.snapshot().selected, [])
})
test("validating files cannot be selected for marketing use", async () => {
  const { api } = fixture(); let selected = false
  api.list = async () => ({ items: [item("pending", "validating")], nextCursor: null })
  api.select = async () => { selected = true; return item() }
  const store = new MaterialsStore("space", api); await store.load({}); store.select("pending"); await store.useSelected()
  assert.equal(selected, false); assert.ok(store.snapshot().error)
})
test("a stale upload rejection cannot abort the current search", async () => {
  const { api } = fixture()
  let rejectUpload: (error: Error) => void = () => {}
  let finishSearch: (value: { items: MaterialUpload[]; nextCursor: null }) => void = () => {}
  api.upload = async () => new Promise((_resolve, reject) => { rejectUpload = reject })
  api.list = async () => new Promise(resolve => { finishSearch = resolve })
  const store = new MaterialsStore("space", api)
  const old = store.upload([new File(["x"], "old.png")])
  const current = store.load({ q: "current" })
  rejectUpload(new AuthError("FORBIDDEN")); await old
  finishSearch({ items: [item("current")], nextCursor: null }); await current
  assert.equal(store.snapshot().loading, false)
  assert.equal(store.snapshot().items[0]?.id, "current")
})
test("loading another page retains previous items without duplicating them", async () => {
  const { api } = fixture()
  api.list = async (_wid, query) => query.cursor === "page-two" ? { items: [item("a"), item("b")], nextCursor: null } : { items: [item("a")], nextCursor: "page-two" }
  const store = new MaterialsStore("space", api); await store.load({ tag: "promo" }); await store.loadMore()
  assert.deepEqual(store.snapshot().items.map(value => value.id), ["a", "b"])
  assert.equal(store.snapshot().nextCursor, null)
})

test("a restricted workspace rejects new uploads with a readable notice and keeps existing items", async () => {
  const { api } = fixture()
  api.upload = async () => { throw new AuthError("WORKSPACE_RESTRICTED") }
  const store = new MaterialsStore("space", api)
  await store.load({})
  await store.upload([new File(["x"], "new.png", { type: "image/png" })])
  const outcome = store.snapshot().outcomes[0]
  assert.equal(outcome.status, "error")
  assert.match(outcome.message, /空间已被平台限制/)
  assert.equal(store.snapshot().items.length, 1)
})
