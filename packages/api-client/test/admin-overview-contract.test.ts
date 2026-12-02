import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"

const root = readFileSync(new URL("../../../contracts/openapi/root.yaml", import.meta.url), "utf8")
const path = readFileSync(new URL("../../../contracts/openapi/paths/platform-admin.yaml", import.meta.url), "utf8")
const component = readFileSync(new URL("../../../contracts/openapi/components/platform-admin.yaml", import.meta.url), "utf8")

test("Admin overview contract exposes permission-scoped sections and stable statuses", () => {
  assert.match(root, /\/admin\/overview:\s*\n\s+\$ref: \.\/paths\/platform-admin\.yaml#\/~1admin~1overview/)
  assert.match(path, /operationId: getAdminOverview/)
  assert.match(component, /AdminOverviewStatus:[\s\S]*?\n\s+enum:[\s\S]*?- ready[\s\S]*?- empty[\s\S]*?- unavailable[\s\S]*?- error/)
  assert.match(component, /AdminOverviewSectionKey:[\s\S]*?- workspaces[\s\S]*?- tickets/)
  assert.doesNotMatch(component, /AdminOverviewItem:[\s\S]*?url:/)
})
