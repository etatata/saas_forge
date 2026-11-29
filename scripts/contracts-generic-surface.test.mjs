import assert from "node:assert/strict"
import { readFile } from "node:fs/promises"
import { fileURLToPath } from "node:url"
import test from "node:test"

const root = fileURLToPath(new URL("..", import.meta.url))

test("OpenAPI and provider defaults expose only generic SaaS capabilities", async () => {
  const [openapi, catalog, bootstrap, adminRoutes] = await Promise.all([
    readFile(`${root}/contracts/openapi/root.yaml`, "utf8"),
    readFile(`${root}/contracts/openapi/components/catalog.yaml`, "utf8"),
    readFile(`${root}/backend/internal/bootstrap/bootstrap.go`, "utf8"),
    readFile(`${root}/backend/internal/httpapi/admin/routes.go`, "utf8"),
  ])

  for (const identifier of ["video-tasks", "marketing-requests", "system-assets", "storyboard", "/works/"]) {
    assert.doesNotMatch(openapi, new RegExp(identifier, "i"))
  }
  for (const identifier of ["marketing_video", "product-still", "video"]) {
    assert.doesNotMatch(catalog, new RegExp(identifier, "i"))
  }
  assert.doesNotMatch(bootstrap, /bailian/i)
  assert.doesNotMatch(adminRoutes, /bailian/i)
})
