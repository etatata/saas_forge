import assert from "node:assert/strict"
import { readdirSync, readFileSync } from "node:fs"
import { join, relative } from "node:path"
import { fileURLToPath } from "node:url"
import test from "node:test"

test("application forms use the shared select and textarea components", () => {
  const app = fileURLToPath(new URL("../", import.meta.url))
  const matches: string[] = []
  for (const directory of ["app", "components"]) {
    const base = join(app, directory)
    for (const file of readdirSync(base, { recursive: true, encoding: "utf8" })) {
      if (file.startsWith("ui/") || !file.endsWith(".tsx")) continue
      const path = join(base, file)
      if (/<(?:select|textarea)\b/.test(readFileSync(path, "utf8"))) matches.push(relative(app, path))
    }
  }
  assert.deepEqual(matches, [])
})
