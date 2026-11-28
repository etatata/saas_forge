import assert from "node:assert/strict"
import { existsSync, readFileSync } from "node:fs"
import { join } from "node:path"
import test from "node:test"

const repoRoot = join(import.meta.dirname, "..", "..", "..")

const removedWebComponents = [
  "components/assets/character-library.tsx",
  "components/assets/materials-library.tsx",
  "components/assets/profile-library.tsx",
  "components/assets/system-library.tsx",
  "components/assets/work-materials.tsx",
  "components/creative",
]

const removedClientFiles = [
  "characters-store.ts",
  "characters.ts",
  "creative-errors.ts",
  "creative-inputs-store.ts",
  "creative-inputs.ts",
  "creative-preference-store.ts",
  "creative-preferences.ts",
  "creative-skills.ts",
  "materials-store.ts",
  "materials.ts",
  "marketing-requests.ts",
  "marketing-quote-store.ts",
  "marketing-quotes.ts",
  "project-license-review.ts",
  "project-list-store.ts",
  "profiles-store.ts",
  "profiles.ts",
  "reference-picker-store.ts",
  "storyboard-document-store.ts",
  "storyboard-documents.ts",
  "storyboard-timeline.ts",
  "storyboards.ts",
  "system-assets-store.ts",
  "wait-recovery-store.ts",
  "works.ts",
]

const removedFixtures = [
  "apps/web/test/preference-render.test.ts",
  "apps/web/test/project-list-render.test.ts",
  "apps/web/test/reference-picker-render.test.ts",
  "apps/web/test/storyboard-impact-render.test.ts",
  "apps/web/test/storyboard-revisions.test.ts",
  "apps/web/test/work-package-selection.test.ts",
  "packages/api-client/test/characters-store.test.ts",
  "packages/api-client/test/creative-inputs-store.test.ts",
  "packages/api-client/test/creative-preferences.test.ts",
  "packages/api-client/test/creative-skills.test.ts",
  "packages/api-client/test/marketing-request-store.test.ts",
  "packages/api-client/test/marketing-requests.test.ts",
  "packages/api-client/test/marketing-quote-store.test.ts",
  "packages/api-client/test/marketing-refresh-recovery.test.ts",
  "packages/api-client/test/materials-store.test.ts",
  "packages/api-client/test/materials.test.ts",
  "packages/api-client/test/project-license-review.test.ts",
  "packages/api-client/test/project-list-store.test.ts",
  "packages/api-client/test/preference-support-store.test.ts",
  "packages/api-client/test/preference-support.test.ts",
  "packages/api-client/test/profiles-store.test.ts",
  "packages/api-client/test/reference-picker-store.test.ts",
  "packages/api-client/test/storyboard-documents.test.ts",
  "packages/api-client/test/storyboard-timeline-ui.test.ts",
  "packages/api-client/test/storyboards.test.ts",
  "packages/api-client/test/wait-recovery-store.test.ts",
  "packages/api-client/test/work-inspections.test.ts",
]

test("merchant-only web components and clients are retired", () => {
  for (const relativePath of removedWebComponents) {
    assert.equal(existsSync(join(repoRoot, "apps/web", relativePath)), false, relativePath)
  }
  for (const file of removedClientFiles) {
    assert.equal(existsSync(join(repoRoot, "packages/api-client/src", file)), false, file)
  }
})

test("merchant-only test fixtures are retired", () => {
  for (const relativePath of removedFixtures) {
    assert.equal(existsSync(join(repoRoot, relativePath)), false, relativePath)
  }
})

test("legacy generated contract no longer publishes retired user paths", () => {
  const source = readFileSync(join(repoRoot, "contracts/openapi/root.yaml"), "utf8")
  const generated = readFileSync(join(repoRoot, "contracts/openapi/openapi.yaml"), "utf8")
  for (const path of [
    "/workspaces/{workspaceId}/assets:",
    "/workspaces/{workspaceId}/projects:",
    "/workspaces/{workspaceId}/creative-drafts:",
    "/workspaces/{workspaceId}/projects/{projectId}/storyboard:",
    "/workspaces/{workspaceId}/works:",
    "/workspaces/{workspaceId}/projects/{projectId}/marketing-requests:",
  ]) {
    assert.equal(source.includes(`  ${path}`), false, `source still publishes ${path}`)
    assert.equal(generated.includes(`  ${path}`), false, `bundle still publishes ${path}`)
  }
})

test("retired client import paths are absent from active source", () => {
  const activeSources = [
    "apps/web/components/billing/billing-usage.tsx",
    "apps/web/components/notifications/notification-inbox.tsx",
    "packages/api-client/src/index.ts",
  ]
  for (const relativePath of activeSources) {
    const source = readFileSync(join(repoRoot, relativePath), "utf8")
    assert.doesNotMatch(source, /api-client\/src\/(creative|characters|materials|marketing|project|profiles|reference|storyboard|system-assets|wait-recovery|works)/)
  }
})
