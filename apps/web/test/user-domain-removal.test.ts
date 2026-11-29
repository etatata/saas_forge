import assert from "node:assert/strict"
import { existsSync, readFileSync } from "node:fs"
import { join } from "node:path"
import test from "node:test"
import { surfaceHosts } from "../lib/surface.ts"

const repoRoot = join(import.meta.dirname, "..", "..", "..")

test("user surface configuration uses USER_ORIGIN", () => {
  assert.deepEqual(surfaceHosts({ USER_ORIGIN: "https://user.example.test", ADMIN_ORIGIN: "https://admin.example.test" }), {
    user: "user.example.test",
    admin: "admin.example.test",
  })
})

const legacyTerm = ["mer", "chant"].join("")

test("legacy identity route group and compatibility files are removed", () => {
  assert.equal(existsSync(join(repoRoot, `apps/web/app/(${legacyTerm})`)), false)
  assert.equal(existsSync(join(repoRoot, `apps/web/components/auth/${legacyTerm}-boundary.tsx`)), false)
  assert.equal(existsSync(join(repoRoot, `apps/web/components/auth/${legacyTerm}-session-context.tsx`)), false)
  assert.equal(existsSync(join(repoRoot, `apps/web/components/${legacyTerm}-sidebar.tsx`)), false)
  assert.equal(existsSync(join(repoRoot, `apps/web/lib/${legacyTerm}-surface-retirement.ts`)), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/user-boundary.tsx")), true)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/user-session-context.tsx")), true)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/user-sidebar.tsx")), true)
})

test("generic admin surface does not ship retired vertical or duplicate route entries", () => {
  for (const path of [
    "apps/web/app/admin/page.tsx",
    "apps/web/app/admin/ai/capabilities/page.tsx",
    "apps/web/app/admin/ai/providers/page.tsx",
    "apps/web/app/admin/billing/page.tsx",
    "apps/web/app/admin/content/page.tsx",
    "apps/web/app/admin/credits/page.tsx",
    "apps/web/app/admin/audit/page.tsx",
    "apps/web/app/admin/(console)/skills/page.tsx",
    "apps/web/app/admin/(console)/skills/[id]/page.tsx",
    "apps/web/app/admin/(console)/skills/[id]/edit/page.tsx",
    "apps/web/app/admin/(console)/skills/new/page.tsx",
    "apps/web/app/admin/(console)/video-tasks/page.tsx",
    "apps/web/app/admin/(console)/video-tasks/[id]/page.tsx",
    "apps/web/app/admin/(console)/system-assets/page.tsx",
  ]) assert.equal(existsSync(join(repoRoot, path)), false, path)
})

test("primary OpenAPI source publishes user contract without retired identifiers", () => {
  const source = readFileSync(join(repoRoot, "contracts/openapi/root.yaml"), "utf8")
  const generated = readFileSync(join(repoRoot, "contracts/openapi/openapi.yaml"), "utf8")
  const identity = readFileSync(join(repoRoot, "contracts/openapi/paths/identity.yaml"), "utf8")
  assert.match(source, /UserSession/)
  assert.match(identity, /operationId: userLogin/)
  assert.doesNotMatch(source, new RegExp(legacyTerm, "i"))
  assert.doesNotMatch(generated, new RegExp(legacyTerm, "i"))
  assert.equal(existsSync(join(repoRoot, "contracts/openapi/saasforge-root.yaml")), false)
  assert.equal(existsSync(join(repoRoot, "contracts/openapi/saasforge-openapi.yaml")), false)
  assert.equal(existsSync(join(repoRoot, "packages/api-client/src/saasforge-schema.d.ts")), false)
})
