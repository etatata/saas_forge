import assert from "node:assert/strict"
import { existsSync, readFileSync } from "node:fs"
import * as moduleAPI from "node:module"
import test from "node:test"
import { fileURLToPath, pathToFileURL } from "node:url"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import ts from "typescript"

type Resolve = (specifier: string, context: { conditions: string[]; parentURL?: string }) => { url: string; shortCircuit?: boolean }
type Load = (url: string, context: { format?: string }) => { format: string; source?: string; shortCircuit?: boolean }
const { registerHooks } = moduleAPI as typeof moduleAPI & { registerHooks(hooks: { resolve(specifier: string, context: unknown, nextResolve: Resolve): unknown; load(url: string, context: unknown, nextLoad: Load): unknown }): unknown }
const appRoot = new URL("../", import.meta.url)
registerHooks({
  resolve(specifier, context, nextResolve) {
    let candidate: URL | string = specifier.startsWith("@/") ? new URL(specifier.slice(2), appRoot) : specifier
    if (candidate instanceof URL && candidate.protocol === "file:" && !existsSync(candidate)) {
      for (const suffix of [".tsx", ".ts"]) {
        const expanded = pathToFileURL(fileURLToPath(candidate) + suffix)
        if (existsSync(expanded)) { candidate = expanded; break }
      }
    }
    return nextResolve(candidate instanceof URL ? candidate.href : candidate, context as never) as never
  },
  load(url, context, nextLoad) {
    if (!url.endsWith(".tsx")) return nextLoad(url, context as never) as never
    return { format: "module", shortCircuit: true, source: 'import __localeReact from "react";\n' + ts.transpileModule(readFileSync(fileURLToPath(url), "utf8"), { compilerOptions: { jsx: ts.JsxEmit.React, jsxFactory: "__localeReact.createElement", jsxFragmentFactory: "__localeReact.Fragment", module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText }
  },
})
const { LocaleSwitcherView } = await import("../components/locale-switcher-view.tsx")

type ViewProps = { locale: string; enabledLocales: readonly string[]; pathname: string; searchParams: URLSearchParams }
function render(props: ViewProps) {
  return renderToStaticMarkup(createElement(LocaleSwitcherView, props))
}

test("locale switcher renders enabled languages with a localized label and active aria-current", () => {
  const html = render({ locale: "en-US", enabledLocales: ["zh-CN", "en-US"], pathname: "/en-US/pricing", searchParams: new URLSearchParams() })
  assert.match(html, /aria-label="Language"/)
  assert.match(html, /<button[^>]*aria-expanded="false"/)
  assert.match(html, /href="\/zh-CN\/pricing"[^>]*aria-label="简体中文"/)
  assert.match(html, /href="\/en-US\/pricing"[^>]*aria-current="page"/)
  assert.match(html, />English</)
})

test("locale switcher keeps auth token and safe returnTo while retaining repeated page queries", () => {
  const auth = render({ locale: "en-US", enabledLocales: ["zh-CN", "en-US"], pathname: "/en-US/register", searchParams: new URLSearchParams([["token", "invite 1"], ["returnTo", "/en-US/app"], ["ignored", "secret"]]) })
  assert.match(auth, /href="\/zh-CN\/register\?token=invite\+1&amp;returnTo=%2Fzh-CN%2Fapp"/)
  assert.doesNotMatch(auth, /ignored/)

  const page = render({ locale: "zh-CN", enabledLocales: ["zh-CN", "en-US"], pathname: "/zh-CN/blog/launch", searchParams: new URLSearchParams([["tag", "one"], ["tag", "two"]]) })
  assert.match(page, /href="\/en-US\/blog\/launch\?tag=one&amp;tag=two"/)
})

test("locale switcher hides an unavailable locale and never interrupts an OAuth callback", () => {
  const single = render({ locale: "zh-CN", enabledLocales: ["zh-CN"], pathname: "/zh-CN", searchParams: new URLSearchParams() })
  assert.equal(single, "")
  assert.doesNotMatch(single, /en-US/)

  const callback = render({ locale: "en-US", enabledLocales: ["zh-CN", "en-US"], pathname: "/en-US/oauth/callback", searchParams: new URLSearchParams("code=one&state=two") })
  assert.equal(callback, "")
})

test("links identify the language of their native labels and expose only configured locales", () => {
  const html = render({ locale: "en-US", enabledLocales: ["unknown", "en-US", "en-US", "zh-CN"], pathname: "/en-US", searchParams: new URLSearchParams() })
  assert.equal((html.match(/<a /g) ?? []).length, 2)
  assert.match(html, /lang="zh-CN"/)
  assert.match(html, /lang="en-US"/)
  const disabled = render({locale: "zh-CN", enabledLocales: ["unknown"], pathname: "/zh-CN", searchParams: new URLSearchParams()})
  assert.equal(disabled, "")
})
