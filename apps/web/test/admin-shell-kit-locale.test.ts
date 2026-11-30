import assert from "node:assert/strict"
import test from "node:test"
import * as moduleAPI from "node:module"
import { existsSync, readFileSync } from "node:fs"
import { fileURLToPath, pathToFileURL } from "node:url"
import ts from "typescript"
import { createElement, type ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"

import { AuthError } from "../../../packages/api-client/src/auth.ts"

const appRoot = new URL("../", import.meta.url)
type ResolveContext = { parentURL?: string }
type ResolveResult = { url: string; shortCircuit?: boolean }
type LoadResult = { format?: string; shortCircuit?: boolean; source?: string }
type NextResolve = (specifier: string, context: ResolveContext) => ResolveResult
type NextLoad = (url: string, context: Record<string, unknown>) => LoadResult
type ResolveHook = (specifier: string, context: ResolveContext, nextResolve: NextResolve) => ResolveResult
type LoadHook = (url: string, context: Record<string, unknown>, nextLoad: NextLoad) => LoadResult
const { registerHooks } = moduleAPI as typeof moduleAPI & { registerHooks(hooks: { resolve: ResolveHook; load: LoadHook }): unknown }
registerHooks({
  resolve(specifier: string, context: ResolveContext, nextResolve: NextResolve) {
    if (specifier === "next/navigation") return { url: pathToFileURL(fileURLToPath(new URL("./test/next-navigation-stub.ts", appRoot))).href, shortCircuit: true }
    if (["@/components/ui/button", "@/components/ui/input", "lucide-react"].includes(specifier)) return { url: pathToFileURL(fileURLToPath(new URL("./test/admin-ui-stub.ts", appRoot))).href, shortCircuit: true }
    let candidate = specifier.startsWith("@/") ? new URL(specifier.slice(2), appRoot) : specifier.startsWith(".") && context.parentURL ? new URL(specifier, context.parentURL) : null
    if (candidate?.protocol === "file:" && !existsSync(candidate)) {
      for (const suffix of [".tsx", ".ts"]) {
        const expanded = pathToFileURL(fileURLToPath(candidate) + suffix)
        if (existsSync(expanded)) { candidate = expanded; break }
      }
    }
    return nextResolve(candidate?.href ?? specifier, context)
  },
  load(url: string, context: Record<string, unknown>, nextLoad: NextLoad) {
    if (!url.endsWith(".tsx")) return nextLoad(url, context)
    return { format: "module", shortCircuit: true, source: 'import __react from "react";\n' + ts.transpileModule(readFileSync(fileURLToPath(url), "utf8"), { compilerOptions: { jsx: ts.JsxEmit.React, jsxFactory: "__react.createElement", jsxFragmentFactory: "__react.Fragment", module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText }
  },
})

const { AdminShell } = await import("../components/admin/admin-shell.tsx")
const kit = await import("../components/admin/console-kit.tsx")

test("AdminShell renders English navigation and locale-aware account link", () => {
  const html = renderToStaticMarkup(createElement(AdminShell as unknown as (props: { email: string; permissions: readonly string[]; locale?: string }) => ReactNode, { email: "admin@example.test", permissions: ["user.read"], locale: "en-US" }, createElement("p", null, "content")))
  assert.match(html, /Admin navigation/)
  assert.match(html, /Workspaces/)
  assert.match(html, /\/admin\/en-US\/login/)
})

test("console kit maps admin errors, permissions and common states by locale", () => {
  assert.equal(kit.errorMessage(new AuthError("FORBIDDEN"), "en-US"), "This account is not allowed to perform this action.")
  assert.equal(kit.permissionLabel("user.read", "en-US"), "User lookup")
  assert.match(kit.formatTime("2026-01-02T03:04:05Z", "en-US"), /2026/)
  assert.match(renderToStaticMarkup(createElement(kit.Forbidden, { permission: "user.read", locale: "en-US" })), /User lookup/)
  const loadState = kit.LoadState as unknown as (props: { state: unknown; permission: string; locale?: string; onRetry: () => void }) => ReactNode
  assert.match(renderToStaticMarkup(createElement(loadState, { state: { status: "loading" }, permission: "user.read", locale: "en-US", onRetry: () => {} }, null)), /Loading/)
  assert.match(renderToStaticMarkup(createElement(loadState, { state: { status: "error", message: "network" }, permission: "user.read", locale: "en-US", onRetry: () => {} }, null)), /Retry/)
})

