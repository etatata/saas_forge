import { readdirSync, readFileSync, statSync } from "node:fs"
import { join, relative } from "node:path"

const root = process.cwd()
const forbiddenTerms = ["merchant", "店映", "video", "marketing", "storyboard", "product-still", "bailian"]
const roots = ["apps/web", "backend/cmd", "backend/internal", "contracts/openapi", "deploy", "packages/api-client", "scripts"]
const extensions = new Set([".go", ".js", ".mjs", ".py", ".ts", ".tsx", ".yaml", ".yml", ".json", ".sql", ".sh", ".md"])

function historical(path) {
  const normalized = path.replaceAll("\\", "/")
  return normalized.startsWith("docs/") || normalized.startsWith("openspec/") ||
    normalized.includes("legacy_conversion") || normalized.endsWith("0010_legacy_to_canonical.sql") ||
    normalized.endsWith("0014_legacy_conversion_audit.sql") || normalized.endsWith("0021_canonical_identity.sql") ||
    normalized.endsWith("canonical_identity_migration_test.go") || normalized.endsWith("canonical_identity_cutover_test.go") ||
    normalized.endsWith("legacy_conversion_test.go")
}

// These files are verification fixtures. They must mention retired identifiers
// to assert their absence or to exercise historical module-boundary cases.
function intentionalIdentifierFixture(path) {
  const normalized = path.replaceAll("\\", "/")
  return normalized === "scripts/check-user-domain-clean.mjs" ||
    normalized === "scripts/check-user-domain-clean.test.mjs" ||
    normalized === "scripts/contracts-generic-surface.test.mjs" ||
    normalized === "scripts/test-domain-imports.sh" ||
    normalized === "apps/web/test/user-domain-removal.test.ts" ||
    normalized.startsWith("backend/cmd/check-domain-imports/")
}

// Generic attachment playback uses the standard media MIME, DOM and ffprobe
// protocols. Keep retired product routes and names visible to the scan.
function attachmentSource(path, source) {
  const userFiles = path === "apps/web/components/workspaces/workspace-files.tsx"
  const transfer = path === "backend/internal/filevault/usecase/project_transfer.go"
  const upload = path === "backend/internal/filevault/usecase/project_uploads.go"
  const browserTest = path === "scripts/browser/project-storage-live.mjs"
  const transferTest = browserTest || path === "packages/api-client/test/workspace-file-transfer.test.ts" ||
    /^backend\/internal\/(?:filevault\/storage\/project(?:_protocol)?|testutil\/(?:browser_object_store|projectfiles\/(?:project_files_postgres|storage_cutovers)))_test\.go$/.test(path)
  if (!(userFiles || transfer || upload || transferTest)) return source

  source = source.replace(/(["'])video\/(?:mp4|webm)\1/g, "")
  if (userFiles) {
    source = source.replace(/<\/?video(?=[\s>])|\.startsWith\((["'])video\/\1\)|\|video\\\/\)/g, "")
  }
  if (transfer) source = source.replace(/strings\.TrimSpace\(string\(output\)\) != "video"/g, "")
  if (browserTest) {
    source = source.replace(/\.(?:locator|querySelector)\((["'])video\1\)|\.videoWidth\b/g, "")
  }
  return source
}

function files(path) {
  const result = []
  for (const entry of readdirSync(path)) {
    const target = join(path, entry)
    if (["node_modules", ".next", "dist", "build"].includes(entry)) continue
    const info = statSync(target)
    if (info.isDirectory()) result.push(...files(target))
    else if (extensions.has(entry.slice(entry.lastIndexOf(".")))) result.push(target)
  }
  return result
}

const violations = []
for (const rootPath of roots) {
  for (const path of files(join(root, rootPath))) {
    const relativePath = relative(root, path)
    if (historical(relativePath) || intentionalIdentifierFixture(relativePath)) continue
    const source = attachmentSource(relativePath.replaceAll("\\", "/"), readFileSync(path, "utf8"))
    if (forbiddenTerms.some(term => source.toLowerCase().includes(term.toLowerCase()))) violations.push(relativePath)
  }
}
if (violations.length) {
  console.error(`active user-domain source contains retired identifiers:\n${violations.join("\n")}`)
  process.exitCode = 1
}
