import assert from "node:assert/strict"
import test from "node:test"
import * as moduleAPI from "node:module"
import { existsSync, readFileSync } from "node:fs"
import { fileURLToPath, pathToFileURL } from "node:url"
import ts from "typescript"
import { createElement, type ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"

import type { MarginCheck } from "../../../packages/api-client/src/tier-pricing.ts"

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
    if (specifier === "./admin-boundary") return { url: "data:text/javascript,export function useAdminSession() { return { permissions: globalThis.catalogTestPermissions ?? ['catalog.read', 'content.read'] } }", shortCircuit: true }
    if (specifier === "./console-kit") return { url: new URL("./test/admin-catalog-load-fixture.ts", appRoot).href, shortCircuit: true }
    if (["@/components/ui/button", "@/components/ui/input"].includes(specifier)) return { url: new URL("./test/admin-ui-stub.ts", appRoot).href, shortCircuit: true }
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

const { AdminLocaleContext, createAdminLocaleValue } = await import("../components/admin/admin-locale-provider.tsx")
const { responses } = await import("./admin-catalog-load-fixture.ts")
const { ProvidersConsole } = await import("../components/admin/providers-console.tsx")
const { CapabilitiesConsole, MarginSummary } = await import("../components/admin/capabilities-console.tsx")
const { SiteDesignConsole } = await import("../components/admin/site-design-console.tsx")

function render(locale: string, child: ReactNode) {
  return renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) }, child))
}

const margin: MarginCheck = {
  creditsPerUnit: "1000", suggestedCredits: "1200", retryMultiplier: "1",
  costPerUnitCny: "9007199254740993.012345", revenuePerCreditCny: "0.000001",
  marginRatio: "0.4123", minimumMarginRatio: "0.3", passed: true,
}

for (const locale of ["zh-CN", "en-US"] as const) {
  test(`margin summary renders localized labels, CNY precision and grouped credits in ${locale}`, () => {
    const html = render(locale, createElement(MarginSummary, { margin }))
    assert.ok(html.includes(locale === "en-US" ? "Highest verified unit cost" : "最高验证单位成本"))
    const money = new Intl.NumberFormat(locale, { style: "currency", currency: "CNY", maximumFractionDigits: 12 })
    assert.ok(html.includes(money.format("9007199254740993.012345")))
    assert.ok(html.includes(money.format(0.000001)))
    assert.ok(html.includes("1,200"))
    assert.ok(html.includes("41.23%"))
  })

  test(`design form renders labels and options in ${locale} while preserving submitted values`, () => {
    const html = render(locale, createElement(SiteDesignConsole))
    for (const label of locale === "en-US" ? ["Environment", "Theme", "Template", "Reason", "Global"] : ["环境", "主题", "模板", "原因", "全局"]) {
      assert.ok(html.includes(label), label)
    }
    assert.match(html, /value="saasforge-default"/)
    assert.match(html, /value="workspace"/)
  })

  test(`capability details link to the providers page in ${locale}`, () => {
    const draft = { capabilityName: "Text", tierName: "Basic", models: [], creditsPerUnit: "1500", unit: "request" }
    responses.set("true", [{ id: "release", tierId: "tier", state: "draft", draft, margin: null, missing: [] }])
    const html = render(locale, createElement(CapabilitiesConsole))
    assert.ok(html.includes(`href="/admin/${locale}/providers"`))
    assert.ok(html.includes("1,500"))
    assert.ok(html.includes(locale === "en-US" ? "Draft price" : "草稿单价"))
  })

  test(`provider overview links to the selected configuration only for permitted readers in ${locale}`, () => {
    const permissions = globalThis as typeof globalThis & { catalogTestPermissions?: string[] }
    responses.set("true", {
      providers: ["openrouter", "replicate", "fal.ai"],
      items: [
        { namespace: "ai-openrouter", provider: "openrouter", source: "database", revision: 17, probeStatus: "passed" },
        { namespace: "ai-replicate", provider: "replicate", source: "unconfigured", revision: 0, probeStatus: "untested" },
        { namespace: "ai-falai", provider: "fal.ai", source: "unconfigured", revision: 0, probeStatus: "untested" },
      ],
    })
    try {
      for (const configRead of [false, true]) {
        permissions.catalogTestPermissions = configRead ? ["catalog.read", "platform-config.read"] : ["catalog.read"]
        const html = render(locale, createElement(ProvidersConsole))
        for (const provider of ["openrouter", "replicate", "fal.ai"]) {
          assert.ok(html.toLowerCase().includes(provider))
          assert.equal(html.includes(`href="/admin/${locale}/platform-config?provider=${provider}"`), configRead)
        }
        assert.match(html, /17/)
      }
    } finally {
      delete permissions.catalogTestPermissions
    }
  })
}

const read = (file: string) => readFileSync(new URL(`../components/admin/${file}`, import.meta.url), "utf8")

test("catalog and design consoles use the admin locale copy boundary", () => {
  for (const file of ["capabilities-console.tsx", "providers-console.tsx", "site-design-console.tsx"]) {
    const source = read(file)
    assert.match(source, /useAdminCopy/)
    assert.match(source, /t\(/)
  }
})

test("catalog links preserve the active admin locale", () => {
  assert.match(read("providers-console.tsx"), /adminLocalePath\(locale/)
})
