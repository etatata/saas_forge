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

const { ProjectListContent } = await import("../components/creative/project-list.tsx")
const noop=()=>{}
function render(patch:Record<string,unknown>={}){
 return renderToStaticMarkup(createElement(ProjectListContent,{workspaceId:'w',state:{items:[],nextCursor:null,query:'',loading:false,loaded:false,stale:false,denied:false,error:'',...patch},onRead:noop,onMore:noop,onSearch:noop}))
}
test('project read failure excludes the empty invitation and provides read-only retry',()=>{
 const html=render({error:'项目列表读取失败'})
 assert.match(html,/项目列表读取失败/);assert.match(html,/重试读取/);assert.doesNotMatch(html,/暂无项目/)
})
test('empty, filtered, stale and denied project states stay separate',()=>{
 assert.match(render({loaded:true}),/暂无项目/)
 const item={id:'p',name:'私有项目',revision:'1',confirmationRequired:false}
 const filtered=render({loaded:true,items:[item],query:'不匹配'})
 assert.match(filtered,/没有匹配/);assert.match(filtered,/清除筛选/);assert.doesNotMatch(filtered,/暂无项目/)
 const stale=render({loaded:true,items:[item],error:'读取失败',stale:true})
 assert.match(stale,/未刷新/);assert.match(stale,/私有项目/)
 assert.doesNotMatch(render({denied:true,items:[item],error:'无权访问'}),/私有项目|打开分镜/)
})
