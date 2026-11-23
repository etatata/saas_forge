import assert from "node:assert/strict"
import { test } from "node:test"
import { buildCreditInput, creditFailureRecovery, creditOperationsAPI } from "../src/credit-operations.ts"
import { AuthError } from "../src/auth.ts"
import { consoleNavigationGroups } from "../src/admin-console.ts"

const draft = { workspaceId: "00000000-0000-0000-0000-000000000001", businessRef: "fixture:debit", kind: "adjustment" as const, direction: "debit" as const, amount: "60", sourceLotId: "00000000-0000-0000-0000-000000000002", reason: "合成调整批准", evidenceRef: "approval:fixture" }
test("a later auth rejection cannot clear an earlier unknown posting result", () => {
  assert.deepEqual(creditFailureRecovery(false, new AuthError("INSUFFICIENT_CREDITS")), { uncertain: false, canEdit: true })
  const lost = creditFailureRecovery(false, new TypeError("synthetic response lost after commit"))
  assert.deepEqual(lost, { uncertain: true, canEdit: false })
  for (const code of ["FORBIDDEN", "REAUTHENTICATION_REQUIRED", "CSRF_REJECTED", "INSUFFICIENT_CREDITS", "CONFLICT"]) {
    assert.deepEqual(creditFailureRecovery(lost.uncertain, new AuthError(code)), { uncertain: true, canEdit: false })
  }
})
test("credit draft preserves exact signed integers and requires a specified debit source", () => {
  assert.deepEqual(buildCreditInput(draft), { workspaceId: draft.workspaceId, businessRef: "fixture:debit", kind: "adjustment", credits: "-60", sourceLotId: draft.sourceLotId, reason: "合成调整批准", evidenceRef: "approval:fixture" })
  for (const amount of ["0", "01", "1.5", "-1", "1e3", "9223372036854775808"]) assert.throws(() => buildCreditInput({ ...draft, amount }))
  assert.throws(() => buildCreditInput({ ...draft, sourceLotId: "" }))
  assert.throws(() => buildCreditInput({ ...draft, kind: "trial" }))
  assert.equal(buildCreditInput({ ...draft, direction: "credit", amount: "9223372036854775807" }).credits, "9223372036854775807")
  assert.equal(buildCreditInput({ ...draft, direction: "credit" }).sourceLotId, undefined)
})
test("credit navigation requires the separate read permission and belongs to admin billing", () => {
  assert.deepEqual(consoleNavigationGroups(["credits.read"]).map(group => [group.id, group.items.map(item => item.href)]), [["billing", ["/admin/credit-adjustments"]]])
  assert.equal(consoleNavigationGroups(["credits.adjust"]).length, 0)
})
test("credit transport uses admin CSRF and preserves the original business body on a network retry", async () => {
  const original = globalThis.fetch
  const writes: RequestInit[] = []
  globalThis.fetch = async (url, init) => {
    if (String(url).endsWith("/csrf")) return Response.json({ csrfToken: "synthetic-credit-csrf" })
    writes.push(init!)
    if (writes.length === 1) throw new TypeError("synthetic lost response")
    return Response.json({ id: "original-receipt" })
  }
  try {
    const input = buildCreditInput(draft)
    await assert.rejects(creditOperationsAPI.adjust(input))
    const result = await creditOperationsAPI.adjust(input)
    assert.equal(result.id, "original-receipt")
    assert.equal(writes[0].body, writes[1].body)
    assert.equal(JSON.parse(String(writes[1].body)).credits, "-60")
    assert.equal((writes[1].headers as Record<string, string>)["X-CSRF-Token"], "synthetic-credit-csrf")
  } finally { globalThis.fetch = original }
})
