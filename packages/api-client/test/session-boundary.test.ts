import assert from "node:assert/strict"
import {test} from "node:test"
import {AuthError,type AuthSession} from "../src/auth.ts"
import {cacheScope,SessionBoundary,type BoundaryAPI} from "../src/session-boundary.ts"
const session=(id="one"):AuthSession=>({userId:id,email:`${id}@example.test`,identityDomain:"user",permissions:[],expiresAt:"2026-11-08T00:00:00Z",reauthenticatedAt:null})
function fixture(){const data={user:"one",member:true};const api:BoundaryAPI={async session(){return session(data.user)},async workspace(id){if(!data.member)throw new AuthError("NOT_FOUND");return {id,name:"test",role:"member",revision:"0",memberCount:2,canConfirmFees:false,restricted:false}}};return {api,data}}
test("removed member cannot resume old workspace content",async()=>{
 const {api,data}=fixture();const guard=new SessionBoundary(api);await guard.check("/zh-CN/app/workspaces/space/settings");assert.equal(guard.snapshot().status,"allowed")
 data.member=false;const checking=guard.check("/zh-CN/app/workspaces/space/settings");assert.equal(guard.snapshot().status,"checking");await checking;assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().scope,"");assert.equal(guard.snapshot().errorCode,"NOT_FOUND")
})
test("locale workspace paths are revalidated with a locale return destination",async()=>{
 const {api}=fixture();let requested="";api.workspace=async(id)=>{requested=id;return {id,name:"test",role:"member",revision:"0",memberCount:2,canConfirmFees:false,restricted:false}}
 const guard=new SessionBoundary(api);await guard.check("/en-US/app/workspaces/space%2Fone/settings")
 assert.equal(requested,"space/one");assert.equal(guard.snapshot().status,"allowed")
})
test("user boundary rejects admin audience and preserves the locale login return path",async()=>{
 const guard=new SessionBoundary({async session(){return {...session(),identityDomain:"admin"}},async workspace(){throw new Error("workspace must not be read")}})
 await guard.check("/en-US/app/workspaces/space/settings")
 assert.equal(guard.snapshot().status,"blocked")
 assert.equal(guard.snapshot().destination,"/en-US/login?returnTo=%2Fen-US%2Fapp%2Fworkspaces%2Fspace%2Fsettings")
 assert.equal(guard.snapshot().scope,"")
})
test("account switch clears identity and workspace cache scope before navigation",async()=>{
 const {api,data}=fixture();const guard=new SessionBoundary(api);await guard.check("/zh-CN/app/workspaces/space/settings");assert.equal(guard.snapshot().scope,cacheScope("user","one","space"));data.user="two";await guard.check("/zh-CN/app/workspaces/space/settings");assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().scope,"");assert.equal(guard.snapshot().destination,"/zh-CN/app")
 assert.notEqual(cacheScope("user","one","space"),cacheScope("user","two","space"));assert.notEqual(cacheScope("user","one","space"),cacheScope("admin","one","space"));assert.notEqual(cacheScope("user","one","space"),cacheScope("user","one","other"))
})
test("logout and late validation responses cannot restore cleared content",async()=>{
 const {api}=fixture();const guard=new SessionBoundary(api);await guard.check("/account")
 let release:(s:AuthSession)=>void=()=>{};api.session=()=>new Promise(resolve=>{release=resolve});const old=guard.check("/account");api.session=async()=>{throw new AuthError("UNAUTHENTICATED")};await guard.check("/account");release(session());await old;assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().destination,"/en-US/login?returnTo=%2Faccount");assert.equal(guard.snapshot().scope,"")
})
test("identity change during workspace validation never exposes mixed account data",async()=>{
 const {api}=fixture();let reads=0;api.session=async()=>session(++reads===1?"one":"two");const guard=new SessionBoundary(api);await guard.check("/zh-CN/app/workspaces/space/settings");assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().scope,"")
})
test("protected child scope is absent until the current initial identity check wins",async()=>{
 const {api}=fixture();let release:(s:AuthSession)=>void=()=>{};api.session=()=>new Promise(resolve=>{release=resolve});const guard=new SessionBoundary(api)
 assert.equal(guard.snapshot().treeScope,"");const old=guard.check("/account");assert.equal(guard.snapshot().treeScope,"")
 api.session=async()=>session("two");await guard.check("/account");assert.equal(guard.snapshot().treeScope,cacheScope("user","two"));assert.equal(guard.snapshot().validatedPath,"/account")
 release(session("one"));await old;assert.equal(guard.snapshot().treeScope,cacheScope("user","two"))
 guard.invalidate();assert.equal(guard.snapshot().status,"checking");assert.equal(guard.snapshot().treeScope,cacheScope("user","two"))
})

test("confirmed access loss clears durable action context while temporary validation failures preserve it",async()=>{
 const {api,data}=fixture();let cleared=0
 const guard=new SessionBoundary(api,()=>{cleared++})
 await guard.check('/zh-CN/app/workspaces/space/settings')
 const current=api.session;api.session=async()=>{throw new TypeError('temporary network failure')}
 await guard.check('/zh-CN/app/workspaces/space/settings');assert.equal(cleared,0)
 api.session=current;await guard.check('/zh-CN/app/workspaces/space/settings');data.member=false
 await guard.check('/zh-CN/app/workspaces/space/settings');assert.equal(cleared,1)
})

test("an explicit session transition discards the old subtree even when the account matches",async()=>{
 const {api}=fixture();let cleared=0;const guard=new SessionBoundary(api,()=>{cleared++})
 await guard.check('/zh-CN/app/workspaces/space/settings');guard.invalidate(true)
 assert.equal(guard.snapshot().treeScope,"");assert.equal(cleared,1)
 await guard.check('/zh-CN/app/workspaces/space/settings');assert.equal(guard.snapshot().status,'allowed')
})

test("direct team access checks the requested membership independently of a previously validated default", async () => {
 const requested: string[] = []
 const { api } = fixture()
 const readWorkspace = api.workspace
 api.workspace = async (id, signal) => {
   requested.push(id)
   if (id === "outsider") throw new AuthError("NOT_FOUND")
   return readWorkspace(id, signal)
 }
 const guard = new SessionBoundary(api)
 await guard.check("/en-US/app/workspaces/default/ai")
 await guard.check("/en-US/app/workspaces/alternate/settings/team")
 assert.equal(guard.snapshot().scope, cacheScope("user", "one", "alternate"))
 assert.equal(guard.snapshot().status, "allowed")
 await guard.check("/en-US/app/workspaces/outsider/settings/team")
 assert.equal(guard.snapshot().status, "blocked")
 assert.equal(guard.snapshot().treeScope, "")
 assert.deepEqual(requested, ["default", "alternate", "outsider"])
})
