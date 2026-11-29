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

test("legacy merchant route group and compatibility files are removed", () => {
  assert.equal(existsSync(join(repoRoot, "apps/web/app/(merchant)")), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/merchant-boundary.tsx")), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/merchant-session-context.tsx")), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/merchant-sidebar.tsx")), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/lib/merchant-surface-retirement.ts")), false)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/user-boundary.tsx")), true)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/auth/user-session-context.tsx")), true)
  assert.equal(existsSync(join(repoRoot, "apps/web/components/user-sidebar.tsx")), true)
})

test("primary OpenAPI source publishes user contract without merchant identifiers", () => {
  const source = readFileSync(join(repoRoot, "contracts/openapi/root.yaml"), "utf8")
  const generated = readFileSync(join(repoRoot, "contracts/openapi/openapi.yaml"), "utf8")
  const identity = readFileSync(join(repoRoot, "contracts/openapi/paths/identity.yaml"), "utf8")
  assert.match(source, /UserSession/)
  assert.match(identity, /operationId: userLogin/)
  assert.doesNotMatch(source, /merchant/i)
  assert.doesNotMatch(generated, /merchant/i)
  assert.equal(existsSync(join(repoRoot, "contracts/openapi/saasforge-root.yaml")), false)
  assert.equal(existsSync(join(repoRoot, "contracts/openapi/saasforge-openapi.yaml")), false)
  assert.equal(existsSync(join(repoRoot, "packages/api-client/src/saasforge-schema.d.ts")), false)
})
