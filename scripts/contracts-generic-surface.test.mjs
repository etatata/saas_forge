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

test("default workspace resolution and selection return the authenticated member's workspace", async () => {
  const paths = await readFile(`${root}/contracts/openapi/paths/workspace.yaml`, "utf8")
  const contract = await readFile(`${root}/contracts/openapi/root.yaml`, "utf8")
  for (const name of ["ensure", "default"]) {
    const route = `/workspaces/${name}:`
    assert.ok(contract.includes(route))
    const operation = paths.split(route)[1]?.split("\n/workspaces")[0] ?? ""
    assert.match(operation, /post:/)
    assert.match(operation, /CSRFToken/)
    assert.match(operation, /schemas\/Workspace\b/)
    for (const status of ["401", "403"]) assert.ok(operation.includes(`'${status}'`))
    if (name === "default") {
      assert.match(operation, /DefaultWorkspaceInput/)
      assert.match(operation, /'404'/)
    }
  }
})
