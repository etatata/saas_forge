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

const { PreferencePanel, PreferenceSummary } = await import("../components/creative/preference-picker.tsx")
const { evaluatePreferences, preferenceMatrix } = await import("../../../packages/api-client/src/creative-preferences.ts")
const combination = { aspectRatio: "9:16", duration: "6s", resolution: "720p" }
const support = { status: "supported" as const, skillVersionId: "11111111-1111-4111-8111-111111111111", digest: "a".repeat(64), combinations: [combination], recommended: combination, sources: [] }
const noop = () => {}
function renderPreference({ value = {}, prompt = "商品", loading = false, error = "", changed = false, unavailable = false }: { value?: Record<string,string>; prompt?: string; loading?: boolean; error?: string; changed?: boolean; unavailable?: boolean } = {}) {
  const view = unavailable ? null : support
  const evaluation = evaluatePreferences({ prompt, explicit: value, matrix: preferenceMatrix(view) })
  return renderToStaticMarkup(createElement(PreferencePanel, { supportState: { loading, error, support: view, skillName: "合成营销", versionChanged: changed }, evaluation, candidates: evaluation.candidates, onUpdate: noop, onResolve: noop, onRetry: noop, onRecheck: noop, onClose: noop, onApply: noop, onSaveDraft: noop }))
}
function applyDisabled(html: string) {
  const button = [...html.matchAll(/<button\b([^>]*)>([\s\S]*?)<\/button>/g)].find(([, , body]) => body.includes("应用设置"))
  assert.ok(button, "real apply control absent")
  return /(?:^|\s)disabled(?:=|\s|$)/.test(button[1])
}

test("hard unsupported candidate cannot render a keep-and-confirm bypass", () => {
  const html = renderPreference({ value: { resolution: "1080p" } })
  assert.equal(applyDisabled(html), true)
  assert.match(html, /1080p/)
  assert.match(html, /保存为未核对草稿/)
  assert.doesNotMatch(html, /保留选择|保留当前选择并确认/)
})

test("loaded support enables only a valid combination and shows its source", () => {
  const html = renderPreference()
  assert.equal(applyDisabled(html), false)
  assert.match(html, /来自已发布推荐/)
  assert.match(html, /已发布技能版本/)
})

test("published production profile is selectable only within the exact skill source", () => {
  const profile={key:"product-still" as const,name:"合成静物规范",visual:"product-still-v1" as const,motion:"slow-push-v1" as const,captions:"noto-cjk-v1" as const,audio:"uploaded-narration-v1" as const,rhythm:"marketing-steady-v1" as const,quality:"marketing-facts-v1" as const}
  const evaluation=evaluatePreferences({prompt:"商品",explicit:{},matrix:preferenceMatrix(support)})
  const props={supportState:{loading:false,error:"",support,skillName:"合成营销",versionChanged:false,productionProfiles:[profile]},evaluation,candidates:evaluation.candidates,onUpdate:noop,onResolve:noop,onRetry:noop,onRecheck:noop,onClose:noop,onApply:noop,onSaveDraft:noop,productionProfileKey:"product-still",onProfileChange:noop}
  const html=renderToStaticMarkup(createElement(PreferencePanel,props))
  assert.match(html,/<select[^>]+aria-label="制作规范"/)
  assert.match(html,/合成静物规范/)
  assert.equal(applyDisabled(html),false)
  const unsupported=renderToStaticMarkup(createElement(PreferencePanel,{...props,productionProfileKey:"unavailable-profile"}))
  assert.equal(applyDisabled(unsupported),true)
})

test("loading failure unknown support and changed version all keep apply disabled", () => {
  for (const state of [{ loading: true }, { error: "合成读取失败" }, { changed: true }, { unavailable: true }]) assert.equal(applyDisabled(renderPreference(state)), true)
  const unknown = renderPreference({ unavailable: true })
  assert.doesNotMatch(unknown, /已读取当前支持配置|720p|1080p/)
  assert.match(unknown, /重试读取支持配置/)
  assert.match(renderPreference({ changed: true }), /重新核对当前版本/)
})


test("confirmation summary names parsed values and prompt or published recommendation source", () => {
 const html = renderToStaticMarkup(createElement(PreferenceSummary, { supportState: { loading: false, error: "", support, skillName: "合成营销", versionChanged: false }, prompt: "做一段9:16的合成商品视频", value: {}, reviewed: true }))
 assert.match(html, /比例：9:16 · 来自提示词/)
 assert.match(html, /时长：6 秒 · 来自已发布推荐/)
 assert.match(html, /已核对规格/)
})

test("revoked support hides previous private candidates and removes actions", () => {
 const evaluation = evaluatePreferences({ prompt: "商品", explicit: { resolution: "private-candidate" } })
 const html = renderToStaticMarkup(createElement(PreferencePanel, { supportState: { loading: false, error: "访问权限已变化", support: null, skillName: "", versionChanged: false, accessLost: true }, evaluation, candidates: evaluation.candidates, onUpdate: noop, onResolve: noop, onRetry: noop, onRecheck: noop, onClose: noop, onApply: noop, onSaveDraft: noop }))
 assert.doesNotMatch(html, /private-candidate|保存为未核对草稿|应用设置/)
})
