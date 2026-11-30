import assert from "node:assert/strict"
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { spawn } from "node:child_process"
import test from "node:test"

const script = fileURLToPath(new URL("./check-user-domain-clean.mjs", import.meta.url))

async function run(directory) {
  return await new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [script], { cwd: directory, stdio: ["ignore", "pipe", "pipe"] })
    let stdout = ""
    let stderr = ""
    child.stdout.on("data", chunk => { stdout += chunk })
    child.stderr.on("data", chunk => { stderr += chunk })
    child.on("error", reject)
    child.on("close", code => resolve({ code, stdout, stderr }))
  })
}

async function sandbox(t, files = {}) {
  const directory = await mkdtemp(join(tmpdir(), "saasforge-domain-clean-"))
  t.after(() => rm(directory, { recursive: true, force: true }))
  for (const root of ["apps/web", "backend/cmd", "backend/internal", "contracts/openapi", "deploy", "packages/api-client", "scripts"]) await mkdir(join(directory, root), { recursive: true })
  for (const [path, source] of Object.entries(files)) {
    const target = join(directory, path)
    await mkdir(join(target, ".."), { recursive: true })
    await writeFile(target, source)
  }
  return directory
}

test("active source scan rejects every retired vertical identifier", async t => {
  const terms = ["merchant", "店映", "video", "marketing", "storyboard", "product-still", "bailian"]
  const directory = await sandbox(t, Object.fromEntries(terms.map((term, index) => [`apps/web/active-${index}.ts`, `const retired = '${term}'\n`])))
  const result = await run(directory)
  assert.notEqual(result.code, 0)
  assert.match(result.stderr, /active user-domain source contains retired identifiers/)
})

test("active source scan includes Python tooling", async t => {
  const directory = await sandbox(t, {
    "scripts/active.py": "legacy = 'video'\n",
  })
  const result = await run(directory)
  assert.notEqual(result.code, 0)
  assert.match(result.stderr, /active user-domain source contains retired identifiers/)
})

test("active source scan excludes historical-only evidence", async t => {
  const directory = await sandbox(t, {
    "docs/development/evidence/legacy.md": "merchant 店映 video marketing storyboard product-still bailian\n",
    "openspec/changes/old/spec.md": "merchant 店映 video marketing storyboard product-still bailian\n",
  })
  const result = await run(directory)
  assert.equal(result.code, 0, result.stderr)
})

test("active source scan excludes intentional negative-test fixtures", async t => {
  const directory = await sandbox(t, {
    "scripts/contracts-generic-surface.test.mjs": "assert.doesNotMatch(source, /bailian|video|marketing/)\n",
    "scripts/test-domain-imports.sh": "fixture=creation_video_tasks\n",
    "apps/web/test/user-domain-removal.test.ts": "const removed = 'video-tasks'\n",
    "backend/cmd/check-domain-imports/ownership.go": "const legacy = 'storyboard'\n",
  })
  const result = await run(directory)
  assert.equal(result.code, 0, result.stderr)
})

test("active source scan accepts a clean generic SaaS baseline", async t => {
  const directory = await sandbox(t, {
    "apps/web/active.ts": "const workflow = 'text.generate'\n",
    "backend/internal/active.go": "package active\n",
  })
  const result = await run(directory)
  assert.equal(result.code, 0, result.stderr)
})

test("generic attachments recognize supported media types, native playback and decoded streams", async t => {
  const directory = await sandbox(t, {
    "apps/web/components/workspaces/workspace-files.tsx": 'const play = item.contentType.startsWith("video/"); const node = <video controls />',
    "backend/internal/filevault/usecase/project_transfer.go": 'package files\nconst mp4 = "video/mp4"\nfunc probe() { if strings.TrimSpace(string(output)) != "video" {} }',
    "packages/api-client/test/workspace-file-transfer.test.ts": 'new File([], "sample.webm", { type: "video/webm" })',
    "scripts/browser/project-storage-live.mjs": 'await page.locator("video"); document.querySelector("video").videoWidth',
  })
  const result = await run(directory)
  assert.equal(result.code, 0, result.stderr)
})

test("file attachments cannot introduce a retired production feature or unrelated product labels", async t => {
  const directory = await sandbox(t, {
    "apps/web/components/workspaces/workspace-files.tsx": 'const types = ["video/mp4"]; const path = "/video/tasks"',
    "backend/internal/filevault/usecase/project_transfer.go": 'package files\nconst feature = "video.image_to_video"',
    "scripts/browser/project-storage-live.mjs": 'const label = "video"; document.querySelector("video")',
    "apps/web/other.tsx": 'export const nav = "video"',
  })
  const result = await run(directory)
  assert.notEqual(result.code, 0)
  for (const name of ["workspace-files.tsx", "project_transfer.go", "project-storage-live.mjs", "other.tsx"]) assert.ok(result.stderr.includes(name), name)
})
