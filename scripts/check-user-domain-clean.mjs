import { readdirSync, readFileSync, statSync } from "node:fs"
import { join, relative } from "node:path"

const root = process.cwd()
const forbidden = ["mer", "chant"].join("")
const forbiddenBrand = ["店", "映"].join("")
const roots = ["apps/web", "backend/cmd", "backend/internal", "contracts/openapi", "deploy", "packages/api-client", "scripts"]
const extensions = new Set([".go", ".js", ".mjs", ".ts", ".tsx", ".yaml", ".yml", ".json", ".sql", ".sh", ".md"])

function historical(path) {
  const normalized = path.replaceAll("\\", "/")
  return normalized.startsWith("docs/") || normalized.startsWith("openspec/") ||
    normalized.includes("legacy_conversion") || normalized.endsWith("0010_legacy_to_canonical.sql") ||
    normalized.endsWith("0014_legacy_conversion_audit.sql") || normalized.endsWith("0021_canonical_identity.sql") ||
    normalized.endsWith("canonical_identity_migration_test.go") || normalized.endsWith("canonical_identity_cutover_test.go") ||
    normalized.endsWith("legacy_conversion_test.go")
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
    if (historical(relativePath)) continue
    const source = readFileSync(path, "utf8")
    if (source.toLowerCase().includes(forbidden) || source.includes(forbiddenBrand)) violations.push(relativePath)
  }
}
if (violations.length) {
  console.error(`active user-domain source contains retired identifiers:\n${violations.join("\n")}`)
  process.exitCode = 1
}
