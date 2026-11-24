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
    return { format: "module", shortCircuit: true, source: 'import __storyboardSSRReact from "react";\n' + ts.transpileModule(readFileSync(fileURLToPath(url), "utf8"), { compilerOptions: { jsx: ts.JsxEmit.React, jsxFactory: "__storyboardSSRReact.createElement", jsxFragmentFactory: "__storyboardSSRReact.Fragment", module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText }
  },
})
const { StoryboardRevisionImpact } = await import("../components/creative/storyboard-revision-impact.tsx")
const { emptyStoryboard } = await import("../../../packages/api-client/src/storyboard-document-store.ts")
const board = {id:'board',workspaceId:'w',projectId:'p',revision:'2',projectRevision:'0',confirmed:false,digest:'a'.repeat(64),content:{...emptyStoryboard(),script:'旧脚本'},updatedAt:'2026-11-13T00:00:00Z'}
test('the rendered local impact names the saved revision and changed script without altering its baseline',()=>{
 const frozen=structuredClone(board)
 const html=renderToStaticMarkup(createElement(StoryboardRevisionImpact,{workspaceId:'w',projectId:'p',board,content:{...board.content,script:'新脚本'},dirty:true,onCompared:()=>assert.fail('render must not mark a comparison complete')}))
 assert.match(html,/本地修改影响（相对已保存修订 2）/);assert.match(html,/<li>脚本已修改<\/li>/)
 assert.deepEqual(board,frozen)
})
test('the rendered saved impact reports an exact previous revision while waiting, including large revisions',()=>{
 const huge={...board,revision:'9007199254740993'}
 const html=renderToStaticMarkup(createElement(StoryboardRevisionImpact,{workspaceId:'w',projectId:'p',board:huge,content:huge.content,dirty:false,onCompared:()=>assert.fail('unloaded history cannot be marked compared')}))
 assert.match(html,/role="status"/);assert.match(html,/修订 9007199254740993 相对修订 9007199254740992/)
 const first={...board,revision:'1'}
 assert.equal(renderToStaticMarkup(createElement(StoryboardRevisionImpact,{workspaceId:'w',projectId:'p',board:first,content:first.content,dirty:false,onCompared:()=>{}})),'')
})

const { MarketingRequestSubmit } = await import('../components/creative/marketing-request-submit.tsx')
test('first sending renders an empty explicit promotion-region field',()=>{
 const html=renderToStaticMarkup(createElement(MarketingRequestSubmit,{workspaceId:'w',input:{draftId:'saved',revision:'1'}}))
 const region=html.match(/<input\b[^>]*aria-label="营销请求推广许可地域"[^>]*>/)?.[0]
 assert.ok(region,'merchant must see the promotion-region choice')
 assert.match(region,/value=""/)
 assert.doesNotMatch(region,/value="CN"/)
})
