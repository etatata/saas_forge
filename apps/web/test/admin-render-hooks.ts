import "react-dom"
import * as moduleAPI from "node:module"
import { existsSync, readFileSync } from "node:fs"
import { fileURLToPath, pathToFileURL } from "node:url"
import ts from "typescript"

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
    if (!context.parentURL || context.parentURL.includes("/node_modules/")) return nextResolve(specifier, context)
    if (specifier === "next-intl") return { url: pathToFileURL(fileURLToPath(new URL("./test/next-intl-stub.ts", appRoot))).href, shortCircuit: true }
    if (specifier === "next/navigation") return { url: pathToFileURL(fileURLToPath(new URL("./test/next-navigation-stub.ts", appRoot))).href, shortCircuit: true }
    if (["@/components/ui/button", "@/components/ui/input"].includes(specifier)) return { url: pathToFileURL(fileURLToPath(new URL("./test/admin-ui-stub.ts", appRoot))).href, shortCircuit: true }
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

