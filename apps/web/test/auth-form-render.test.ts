import assert from "node:assert/strict"
import test from "node:test"
import * as moduleAPI from "node:module"
import type { ResolveHookContext, ResolveFnOutput, LoadHookContext, LoadFnOutput } from "node:module"
import { readFileSync, existsSync } from "node:fs"
import { fileURLToPath, pathToFileURL } from "node:url"
import ts from "typescript"
import { createElement } from "react"
import "react/jsx-runtime"
import { renderToStaticMarkup } from "react-dom/server"

// Node 24 supplies synchronous hooks; this app still uses the Node 20 type package.
type Resolve = (specifier: string, context: ResolveHookContext) => ResolveFnOutput
type Load = (url: string, context: LoadHookContext) => LoadFnOutput
const { registerHooks } = moduleAPI as typeof moduleAPI & { registerHooks(hooks: {
  resolve(specifier: string, context: ResolveHookContext, nextResolve: Resolve): ResolveFnOutput
  load(url: string, context: LoadHookContext, nextLoad: Load): LoadFnOutput
}): unknown }
// Render the real components, including their UI dependencies, without hydration.
const appRoot = new URL("../", import.meta.url)
registerHooks({
  resolve(specifier, context, nextResolve) {
    let candidate = specifier.startsWith("@/") ? new URL(specifier.slice(2), appRoot) : specifier.startsWith(".") && context.parentURL ? new URL(specifier, context.parentURL) : null
    if (candidate?.protocol === "file:" && !existsSync(candidate)) {
      for (const suffix of [".tsx", ".ts"]) {
        const expanded = pathToFileURL(fileURLToPath(candidate) + suffix)
        if (existsSync(expanded)) { candidate = expanded; break }
      }
    }
    return nextResolve(candidate?.href ?? specifier, context)
  },
  load(url, context, nextLoad) {
    if (!url.endsWith(".tsx")) return nextLoad(url, context)
    return { format: "module", shortCircuit: true, source: 'import __authSSRReact from "react";\n' + ts.transpileModule(readFileSync(fileURLToPath(url), "utf8"), { compilerOptions: { jsx: ts.JsxEmit.React, jsxFactory: "__authSSRReact.createElement", jsxFragmentFactory: "__authSSRReact.Fragment", module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText }
  },
})
const { AuthPanel } = await import("../components/auth/auth-panel.tsx")
const { InvitedRegistration } = await import("../components/auth/invited-registration.tsx")
const { MagicLinkForm } = await import("../components/auth/magic-link-form.tsx")
for (const domain of ["merchant", "admin"] as const) {
  for (const mode of ["login", "verify_email", "reset_password"] as const) {
    test(`${domain} ${mode} never serializes native form fields into the URL before hydration`, () => {
      const html = renderToStaticMarkup(createElement(AuthPanel, { domain, mode }))
      const forms = [...html.matchAll(/<form\b([^>]*)>/g)]
      assert.ok(forms.length > 0)
      for (const [, attributes] of forms) {
        const method = attributes.match(/\bmethod="([^"]+)"/i)?.[1] ?? "get"
        assert.equal(method.toLowerCase(), "post", "native submission would serialize sensitive fields into the query string")
      }
    })
  }
}
test("invited registration keeps passwords out of native submission URLs", () => {
  const html = renderToStaticMarkup(createElement(InvitedRegistration))
  const forms = [...html.matchAll(/<form\b([^>]*)>/g)]
  assert.ok(forms.length > 0)
  for (const [, attributes] of forms) assert.match(attributes, /\bmethod="post"/i)
})

test("magic-link form posts through the hydrated client flow", () => {
  const html = renderToStaticMarkup(createElement(MagicLinkForm, { locale: "en-US" }))
  assert.match(html, /<form[^>]*method="post"/i)
  assert.match(html, /name="email"/i)
  assert.match(html, /Send link/i)
})
