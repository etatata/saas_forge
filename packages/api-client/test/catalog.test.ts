import assert from "node:assert/strict"
import { test } from "node:test"
import { AuthError } from "../src/auth.ts"
import { consoleSections, permissionLabels } from "../src/admin-console.ts"
import { canConfigureCatalog, canPublishSkills, catalogAPI, CatalogPublishBlockedError, describeMissing, emptySkillDraft, publicationLabel } from "../src/catalog.ts"

type Call = { url: string; init?: RequestInit }
function mockFetch(handler: (url: string, init?: RequestInit) => Response) {
  const calls: Call[] = []
  const original = globalThis.fetch
  globalThis.fetch = async (input, init) => { const url = String(input); calls.push({ url, init }); return handler(url, init) }
  return { calls, restore: () => { globalThis.fetch = original } }
}

test("catalog reads come from the admin host with search and filter in the query", async () => {
  const mock = mockFetch(() => Response.json({ items: [], pageInfo: { nextCursor: null } }))
  try {
    await catalogAPI.skills({ search: "营销", publication: "published" }, null, new AbortController().signal)
    await catalogAPI.skills({ search: "", publication: "" }, "next", new AbortController().signal)
    await catalogAPI.preview("s 1", "v1", new AbortController().signal)
  } finally { mock.restore() }
  assert.equal(mock.calls[0].url, "/api/v1/admin/catalog/skills?limit=20&q=%E8%90%A5%E9%94%80&publication=published")
  assert.equal(mock.calls[0].init?.method, "GET")
  assert.equal(mock.calls[0].init?.referrerPolicy, "origin")
  assert.equal(mock.calls[1].url, "/api/v1/admin/catalog/skills?limit=20&cursor=next")
  assert.equal(mock.calls[2].url, "/api/v1/admin/catalog/skills/s%201/versions/v1/preview")
})

test("draft saves and publication send the expected revision with the admin CSRF token", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ skill: { id: "s1" } }))
  const draft = emptySkillDraft(["zh-CN"])
  try {
    await catalogAPI.create("marketing_video", draft)
    await catalogAPI.saveDraft("s1", "3", draft)
    await catalogAPI.publish("s1", "4", "v2")
  } finally { mock.restore() }
  const writes = mock.calls.filter(call => !call.url.endsWith("/csrf"))
  assert.deepEqual(mock.calls.filter(call => call.url.endsWith("/csrf")).map(call => call.url), Array(3).fill("/api/v1/admin/auth/csrf"))
  assert.deepEqual(writes.map(call => call.url), ["/api/v1/admin/catalog/skills", "/api/v1/admin/catalog/skills/s1/versions", "/api/v1/admin/catalog/skills/s1/publish"])
  assert.equal((writes[2].init?.headers as Record<string, string>)["X-CSRF-Token"], "admin-csrf")
  assert.deepEqual(JSON.parse(String(writes[0].init?.body)), { code: "marketing_video", draft })
  assert.deepEqual(JSON.parse(String(writes[1].init?.body)), { expectedRevision: "3", draft })
  assert.deepEqual(JSON.parse(String(writes[2].init?.body)), { expectedRevision: "4", versionId: "v2" })
})

test("a blocked publication keeps every missing item with readable Chinese", async () => {
  const details = [{ code: "route_missing", field: "video.image_to_video" }, { code: "copy_missing", field: "en.inputs.prompt" }, { code: "workflow_missing" }]
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ code: "CATALOG_PUBLISH_BLOCKED", messageKey: "catalog.publishBlocked", params: {}, details, requestId: "r" }, { status: 422 }))
  try {
    await assert.rejects(catalogAPI.publish("s1", "1", "v1"), (error: unknown) => {
      assert.ok(error instanceof CatalogPublishBlockedError)
      assert.ok(error instanceof AuthError)
      assert.equal(error.code, "CATALOG_PUBLISH_BLOCKED")
      assert.deepEqual(error.missing, details)
      return true
    })
  } finally { mock.restore() }
  assert.match(describeMissing(details[0]), /video\.image_to_video.*路由/)
  assert.match(describeMissing(details[1]), /English.*prompt/)
  assert.match(describeMissing(details[2]), /执行规则/)
  assert.match(describeMissing({ code: "something_new", field: "x" }), /something_new/)
})

test("other failures stay plain errors with their codes", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ code: "CONFLICT" }, { status: 409 }))
  try {
    await assert.rejects(catalogAPI.saveDraft("s1", "1", emptySkillDraft(["zh-CN"])), (error: unknown) => error instanceof AuthError && !(error instanceof CatalogPublishBlockedError) && error.code === "CONFLICT")
  } finally { mock.restore() }
  assert.match(new AuthError("CATALOG_CODE_TAKEN").message, /标识/)
})

test("console entries follow catalog permissions", () => {
  assert.deepEqual(consoleSections(["catalog.read"]).map(section => section.href), ["/admin", "/admin/capabilities", "/admin/providers", "/admin/skills"])
  assert.deepEqual(consoleSections(["catalog.configure", "skill.publish"]).map(section => section.href), ["/admin"])
  assert.equal(permissionLabels["catalog.read"], "目录查看")
  assert.equal(permissionLabels["catalog.configure"], "目录配置")
  assert.equal(canConfigureCatalog(["catalog.read"]), false)
  assert.equal(canConfigureCatalog(["catalog.read", "catalog.configure"]), true)
  assert.equal(canPublishSkills(["catalog.read", "catalog.configure"]), false)
  assert.equal(canPublishSkills(["catalog.read", "skill.publish"]), true)
})

test("drafts start with an entry per enabled locale and publication states are labelled", () => {
  const draft = emptySkillDraft(["zh-CN", "en"])
  assert.deepEqual(Object.keys(draft.display), ["zh-CN", "en"])
  assert.equal(draft.workflow, null)
  assert.deepEqual(draft.capabilities, [])
  assert.equal(publicationLabel("changed"), "有未发布修改")
  assert.equal(publicationLabel("unpublished"), "未发布")
})

test("skill status operations preserve reasons, dependencies and server refusal", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : url.endsWith("/template-dependencies") ? Response.json([{ id: "t1", code: "demo", status: "active", version: 1 }]) : Response.json({ code: "FORBIDDEN" }, { status: 403 }))
  try {
    assert.equal((await catalogAPI.dependencies("s/1"))[0].id, "t1")
    await assert.rejects(catalogAPI.setStatus("s/1", "emergency_stopped", "许可撤销"), (e: unknown) => e instanceof AuthError && e.code === "FORBIDDEN")
    const write = mock.calls.find(c => c.url.endsWith("/status"))!
    assert.equal(write.url, "/api/v1/admin/catalog/skills/s%2F1/status")
    assert.deepEqual(JSON.parse(String(write.init?.body)), { status: "emergency_stopped", reason: "许可撤销" })
  } finally { mock.restore() }
})
