import assert from "node:assert/strict"
import test from "node:test"

import { consoleGroupDefinitions, consoleNavigationGroups, consoleSections } from "../src/admin-console.ts"

test("admin navigation exposes stable section and group identifiers", () => {
  const sections = consoleSections(["user.read", "catalog.read"])
  assert.deepEqual(sections.map(section => section.id), ["overview", "workspaces", "users", "capabilities", "providers"])
  assert.equal(sections[1].labelKey, "navigation.sections.workspaces")
  assert.deepEqual(consoleGroupDefinitions.map(group => [group.id, group.labelKey]), [
    ["content", "navigation.groups.content"],
    ["accounts", "navigation.groups.accounts"],
    ["ai", "navigation.groups.ai"],
    ["billing", "navigation.groups.billing"],
    ["monitoring", "navigation.groups.monitoring"],
    ["support", "navigation.groups.support"],
    ["settings", "navigation.groups.settings"],
  ])
  assert.deepEqual(consoleNavigationGroups(["catalog.read"]).map(group => group.id), ["ai"])
})

test("navigation descriptors leave presentation copy to the selected locale", () => {
  for (const descriptor of [...consoleSections(["user.read"]), ...consoleGroupDefinitions]) {
    assert.equal("label" in descriptor, false)
  }
})
