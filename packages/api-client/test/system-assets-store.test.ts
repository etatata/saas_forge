import { test } from "node:test"
import assert from "node:assert/strict"
import { AuthError } from "../src/auth.ts"
import { SystemAssetsStore } from "../src/system-assets-store.ts"
import type { ProjectSystemAsset, SystemAsset } from "../src/system-assets.ts"
import type { ProfileProject } from "../src/profiles.ts"

const music: SystemAsset = { id: "a1", name: "轻快开场", kind: "music", contentType: "audio/wav", media: { kind: "audio", contentType: "audio/wav", durationSeconds: 2, streams: 1 }, previewable: true, generationPurposes: ["marketing"] }
const effect: SystemAsset = { ...music, id: "a2", name: "咖啡馆氛围", kind: "sound_effect", generationPurposes: [] }
const project: ProfileProject = { id: "p1", name: "春季活动", revision: "0", confirmationRequired: false, requiredConfirmations: [], selections: [] }
const reference = (state: ProjectSystemAsset["state"], alternatives: SystemAsset[] = []): ProjectSystemAsset => ({ projectId: "p1", assetId: "a1", versionId: "av1", fileId: "f1", purpose: "marketing", selectedBy: "u1", selectedAt: "2026-11-08T00:00:00Z", name: "轻快开场", kind: "music", state, alternatives })

test("a closed platform switch shows no assets and blocks selection locally", async () => {
  let selected = false
  const store = new SystemAssetsStore("w1", {
    list: async () => ({ open: false, items: [], nextCursor: null }),
    select: async () => { selected = true; throw new Error("unexpected") },
  })
  await store.load({ kind: "", q: "" })
  assert.equal(store.snapshot().open, false)
  assert.deepEqual(store.snapshot().items, [])
  assert.equal(await store.select("a1"), false)
  assert.equal(selected, false)
})

test("kind and search filters reach the API and load more appends", async () => {
  const queries: unknown[] = []
  const store = new SystemAssetsStore("w1", {
    list: async (_w, query) => { queries.push(query); return query.cursor ? { open: true, items: [effect], nextCursor: null } : { open: true, items: [music], nextCursor: "c1" } },
  })
  await store.load({ kind: "music", q: " 开场 " })
  await store.loadMore()
  assert.deepEqual(queries, [{ kind: "music", q: "开场", cursor: "" }, { kind: "music", q: "开场", cursor: "c1" }])
  assert.deepEqual(store.snapshot().items.map(i => i.id), ["a1", "a2"])
  assert.equal(store.snapshot().nextCursor, null)
})

test("selection needs a project, reports duplicates and refreshes affected references", async () => {
  const selections: unknown[] = []
  let created = true
  const store = new SystemAssetsStore("w1", {
    list: async () => ({ open: true, items: [music, effect], nextCursor: null }),
    projects: async () => ({ items: [project], nextCursor: null }),
    select: async (_w, asset, input) => { selections.push([asset, input]); return { reference: reference("usable"), created } },
    references: async () => ({ projectId: "p1", open: true, items: [reference("usable")] }),
  })
  await store.load({ kind: "", q: "" })
  assert.equal(await store.select("a1"), false)
  assert.match(store.snapshot().error, /先选择项目/)
  await store.loadProjects()
  assert.equal(store.snapshot().projectId, "p1")
  assert.equal(await store.select("a1"), true)
  assert.deepEqual(selections[0], ["a1", { projectId: "p1", purpose: "marketing" }])
  assert.match(store.snapshot().notice, /已选入「春季活动」/)
  assert.equal(store.snapshot().references.length, 1)
  assert.equal(store.snapshot().references[0].versionId, "av1")
  created = false
  assert.equal(await store.select("a1"), true)
  assert.match(store.snapshot().notice, /已在「春季活动」中/)
})

test("preview-only and archived assets explain why selection is refused", async () => {
  let code = "SYSTEM_ASSET_NOT_USABLE"
  const store = new SystemAssetsStore("w1", {
    list: async () => ({ open: true, items: [effect], nextCursor: null }),
    projects: async () => ({ items: [project], nextCursor: null }),
    select: async () => { throw new AuthError(code) },
    references: async () => ({ projectId: "p1", open: true, items: [reference("archived", [music])] }),
  })
  await store.load({ kind: "", q: "" })
  await store.loadProjects()
  assert.equal(await store.select("a2"), false)
  assert.match(store.snapshot().error, /仅开放试听/)
  code = "SYSTEM_ASSET_ARCHIVED"
  assert.equal(await store.select("a2"), false)
  assert.match(store.snapshot().error, /已下架/)
  assert.equal(store.snapshot().references[0].state, "archived")
  assert.equal(store.snapshot().references[0].alternatives[0].id, "a1")
  code = "SYSTEM_ASSETS_CLOSED"
  assert.equal(await store.select("a2"), false)
  assert.equal(store.snapshot().open, false)
  assert.deepEqual(store.snapshot().items, [])
})

test("loading projects on mount does not cancel the asset list", async () => {
  let release = () => {}
  const store = new SystemAssetsStore("w1", {
    list: (_w, _q, signal) => new Promise((resolve, reject) => {
      signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")))
      release = () => resolve({ open: true, items: [music], nextCursor: null })
    }),
    projects: async () => ({ items: [project], nextCursor: null }),
    references: async () => ({ projectId: "p1", open: true, items: [] }),
  })
  const listing = store.load({ kind: "", q: "" })
  await store.loadProjects()
  release()
  await listing
  assert.equal(store.snapshot().open, true)
  assert.deepEqual(store.snapshot().items.map(i => i.id), ["a1"])
  assert.equal(store.snapshot().projectId, "p1")
  assert.equal(store.snapshot().pending, false)
})

test("a lost session locks the page", async () => {
  const store = new SystemAssetsStore("w1", { list: async () => { throw new AuthError("UNAUTHENTICATED") } })
  await store.load({ kind: "", q: "" })
  assert.equal(store.snapshot().denied, true)
})
