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

const { ReferencePanel } = await import("../components/creative/reference-picker.tsx")
const noop=()=>{}
const item={kind:'file' as const,id:'11111111-1111-4111-8111-111111111111',versionId:'22222222-2222-4222-8222-222222222222',name:'真实合成图片',revision:'1',state:'ready',mediaKind:'image'}
function render(patch:Record<string,unknown>={},purpose:'first_frame'|'visual_reference'='first_frame'){
 return renderToStaticMarkup(createElement(ReferencePanel,{state:{items:[item],selected:[],kind:'file',query:'',nextCursor:null,loading:false,checking:false,uploading:false,uploadRetryAvailable:false,error:'',notice:'',denied:false,...patch},purpose,workspaceId:'space',allowedKinds:['file'],region:'CN',onRegion:noop,onKind:noop,onQuery:noop,onToggle:noop,onRemove:noop,onRetry:noop,onMore:noop,onUpload:noop,onApply:noop,onClose:noop}))
}
test('reference panel shows exact identities, purpose and candidacy without raw ID fields',()=>{
 const html=render();assert.match(html,/真实合成图片/);assert.match(html,/22222222-2222-4222-8222-222222222222/);assert.match(html,/视频单首帧/);assert.doesNotMatch(html,/资料引用 ID|附件候选名称/);assert.match(html,/不报价|不扣费/)
})
test('unsupported visual use has explicit refusal and no enabled selection',()=>{
 const html=render({},'visual_reference');assert.match(html,/不支持附件视觉参考/);assert.match(html,/<input[^>]*disabled/)
})
test('failed reads are not empty and revoked scope hides private selections',()=>{
 const failure=render({items:[],error:'读取失败'});assert.match(failure,/读取失败/);assert.doesNotMatch(failure,/没有匹配/)
 const denied=render({denied:true,error:'访问权限已变化',selected:[item]});assert.doesNotMatch(denied,/真实合成图片|使用所选资料/)
})
test('original upload retry remains available after a successful list read clears its error',()=>{
 const html=render({uploadRetryAvailable:true,error:''});assert.match(html,/重试原上传/)
})
