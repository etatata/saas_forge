import assert from "node:assert/strict"
import { test } from "node:test"
import { WorkspaceStore } from "../src/workspace-store.ts"
import type { Workspace, WorkspaceAPI } from "../src/workspaces.ts"
import { AuthError } from "../src/auth.ts"
function fixture() {
 const spaces:Record<string,Workspace>={a:{id:"a",name:"空间 A",role:"owner",revision:"0",canConfirmFees:true,memberCount:1,restricted:false},b:{id:"b",name:"空间 B",role:"owner",revision:"0",canConfirmFees:true,memberCount:1,restricted:false}}
 const api:WorkspaceAPI={
  async ensure(){return {...spaces.a}},async get(id){if(!spaces[id])throw new AuthError("NOT_FOUND");return {...spaces[id]}},async list(){return {items:Object.values(spaces).map(x=>({...x})),pageInfo:{nextCursor:null}}},
  async rename(id,name,revision){if(spaces[id].revision!==revision)throw new AuthError("CONFLICT");spaces[id]={...spaces[id],name,revision:String(Number(revision)+1)};return {...spaces[id]}},
  async setDefault(id,signal){return api.get(id,signal)},
  async create(name){spaces.c={...spaces.a,id:"c",name};return {workspaceId:"c",name}},
 }
 return {api,spaces}
}
test("dirty switch cancellation and target failure preserve active space and input",async()=>{
 const {api}=fixture();const store=new WorkspaceStore(api);await store.start("a");store.edit("未保存内容")
 await store.requestSwitch("b");assert.equal(store.snapshot().current?.id,"a");assert.equal(store.snapshot().target,"b")
 await store.resolveSwitch("cancel");assert.equal(store.snapshot().draft,"未保存内容");assert.equal(store.snapshot().target,null)
 await store.requestSwitch("missing");await store.resolveSwitch("discard")
 assert.equal(store.snapshot().current?.id,"a");assert.equal(store.snapshot().draft,"未保存内容");assert.ok(store.snapshot().error)
})
test("save then switch persists old draft and discarding changes applies only after successful read",async()=>{
 const {api,spaces}=fixture();const store=new WorkspaceStore(api);await store.start("a");store.edit("已保存 A")
 await store.requestSwitch("b");await store.resolveSwitch("save")
 assert.equal(spaces.a.name,"已保存 A");assert.equal(store.snapshot().current?.id,"b");assert.equal(store.snapshot().draft,"空间 B")
 store.edit("丢弃 B");await store.requestSwitch("a");await store.resolveSwitch("discard")
 assert.equal(spaces.b.name,"空间 B");assert.equal(store.snapshot().draft,"已保存 A")
})
test("save conflict keeps the current draft and blocks the switch",async()=>{
 const {api,spaces}=fixture();const store=new WorkspaceStore(api);await store.start("a");store.edit("本地改动");spaces.a.revision="1"
 await store.requestSwitch("b");await store.resolveSwitch("save")
 assert.equal(store.snapshot().current?.id,"a");assert.equal(store.snapshot().draft,"本地改动");assert.ok(store.snapshot().error)
})
test("late response from an abandoned space cannot replace the active context",async()=>{
 const {api}=fixture();const get=api.get;let release:(w:Workspace)=>void=()=>{}
 api.get=async(id,signal)=>id==="a"?new Promise<Workspace>(r=>{release=r}):get(id,signal)
 const store=new WorkspaceStore(api);const older=store.start("a");await store.start("b");release({id:"a",name:"过时数据",role:"owner",revision:"0",canConfirmFees:true,memberCount:1,restricted:false});await older
 assert.equal(store.snapshot().current?.id,"b");assert.equal(store.snapshot().draft,"空间 B")
})
test("retry after lost create response reuses intent and obtains one created workspace",async()=>{
 const {api}=fixture();const receipts=new Map<string,{workspaceId:string,name:string}>();let lose=true
 api.create=async(name,key)=>{if(!receipts.has(key))receipts.set(key,{workspaceId:"c",name});if(lose){lose=false;throw new Error("response lost")};return receipts.get(key)!}
 const originalGet=api.get;api.get=async(id,signal)=>id==="c"?{id:"c",name:"新增",role:"owner",revision:"0",canConfirmFees:true,memberCount:1,restricted:false}:originalGet(id,signal)
 const store=new WorkspaceStore(api);await store.start("a");assert.equal(await store.create("新增"),false);assert.equal(await store.create("新增"),true)
 assert.equal(receipts.size,1);assert.equal(store.snapshot().current?.id,"c")
})
test("revocation confirmed while refreshing the current space clears its cached data",async()=>{
 const {api,spaces}=fixture();const store=new WorkspaceStore(api);await store.start("a");store.edit("曾获授权的草稿");delete spaces.a;await store.refresh()
 assert.equal(store.snapshot().current,null);assert.equal(store.snapshot().draft,"");assert.deepEqual(store.snapshot().spaces,[]);assert.ok(store.snapshot().error)
})

test("a failed default selection retains the draft and the same target can be retried before navigation", async () => {
 const { api } = fixture()
 const steps: string[] = []
 let available = false
 api.setDefault = async (id, signal) => {
   steps.push("default " + id)
   if (!available) throw new AuthError("FORBIDDEN")
   return api.get(id, signal)
 }
 const store = new WorkspaceStore(api, id => steps.push("navigate " + id))
 await store.start("a")
 store.edit("draft")
 await store.requestSwitch("b")
 await store.resolveSwitch("discard")
 assert.deepEqual(steps, ["default b"])
 assert.equal(store.snapshot().current?.id, "a")
 assert.equal(store.snapshot().target, "b")
 assert.equal(store.snapshot().draft, "draft")
 assert.ok(store.snapshot().error)
 available = true
 await store.resolveSwitch("discard")
 assert.deepEqual(steps, ["default b", "default b", "navigate b"])
 assert.equal(store.snapshot().current?.id, "b")
})

test("clean creation and switching after saving both persist the selected preference", async () => {
 const { api } = fixture()
 const steps: string[] = []
 const rename = api.rename
 api.rename = async (...args) => { steps.push("rename " + args[0]); return rename(...args) }
 api.setDefault = async (id, signal) => { steps.push("default " + id); return api.get(id, signal) }
 const store = new WorkspaceStore(api, id => steps.push("navigate " + id))
 await store.start("a")
 store.edit("saved name")
 await store.requestSwitch("b")
 await store.resolveSwitch("save")
 assert.deepEqual(steps, ["rename a", "default b", "navigate b"])
 await store.create("new workspace")
 assert.deepEqual(steps.slice(3), ["default c", "navigate c"])
})

test("workspace store exposes stable message descriptors for the UI", async () => {
 const {api}=fixture();const store=new WorkspaceStore(api);await store.start("missing")
 assert.equal(store.snapshot().error?.key,"errors.notFound")
})
