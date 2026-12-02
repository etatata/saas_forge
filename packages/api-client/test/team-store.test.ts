import assert from "node:assert/strict"
import { test } from "node:test"
import { AuthError } from "../src/auth.ts"
import { TeamStore } from "../src/team-store.ts"
import type { TeamAPI, TeamMember, TeamRole, TeamInvitation } from "../src/team.ts"
import type { Workspace } from "../src/workspaces.ts"
function fixture(){
 const state:{role:TeamRole,members:TeamMember[],invitations:TeamInvitation[],verified:boolean}={role:"owner",members:[{userId:"self",email:"self@example.test",nickname:"",role:"owner",revision:"0",joinedAt:"2026-11-07T12:00:00Z"},{userId:"member",email:"member@example.test",nickname:"",role:"member",revision:"0",joinedAt:"2026-11-07T12:00:00Z"}],invitations:[{id:"inv-1",email:"private@example.test",role:"member",status:"pending",expiresAt:"2026-11-14T12:00:00Z"}],verified:false}
 const api:TeamAPI={
  async workspace(id){return {id,name:id,role:state.role,revision:"0",canConfirmFees:state.role==="owner",memberCount:state.members.length,restricted:false}},
  async session(){return {userId:"self",email:"self@example.test",identityDomain:"user",permissions:[],expiresAt:"2026-11-08T00:00:00Z",reauthenticatedAt:null}},
  async members(){return {items:state.members.map(m=>({...m})),pageInfo:{nextCursor:null}}},
  async invitations(){if(state.role==="member")throw new AuthError("FORBIDDEN");return {items:state.invitations.map(x=>({...x})),pageInfo:{nextCursor:null}}},
  async invite(_id,email,role){if(!state.verified)throw new AuthError("REAUTHENTICATION_REQUIRED");state.invitations.push({id:"new",email,role,status:"pending",expiresAt:"2026-11-14T12:00:00Z"});return {id:"new",expiresAt:"2026-11-14T12:00:00Z"}},
  async revoke(_id,id){state.invitations=state.invitations.filter(x=>x.id!==id)},
  async role(_id,member,role){const current=state.members.find(x=>x.userId===member.userId)!;if(current.revision!==member.revision)throw new AuthError("CONFLICT");current.role=role;current.revision=String(Number(current.revision)+1);if(member.userId==="self")state.role=role;return {...current}},
  async remove(_id,member){state.members=state.members.filter(x=>x.userId!==member.userId)},
  async verify(){state.verified=true},
 }
 return {api,state}
}
test("ordinary team member can read roster without retaining private invitations",async()=>{
 const {api,state}=fixture();state.role="member";state.members[0].role="member";const store=new TeamStore(api);await store.load("space")
 assert.equal(store.snapshot().workspace?.role,"member");assert.equal(store.snapshot().members.length,2);assert.deepEqual(store.snapshot().invitations,[]);assert.equal(store.snapshot().error,null)
})
test("self-demotion reloads current role and clears manager-only invitation data",async()=>{
 const {api}=fixture();const store=new TeamStore(api);await store.load("space");assert.equal(store.snapshot().invitations.length,1)
 const self=store.snapshot().members.find(m=>m.userId==="self")!;assert.equal(await store.changeRole(self,"member"),true)
 assert.equal(store.snapshot().workspace?.role,"member");assert.deepEqual(store.snapshot().invitations,[])
})
test("role conflict preserves current visible role and does not retry the write",async()=>{
 const {api,state}=fixture();const store=new TeamStore(api);await store.load("space");assert.equal(store.snapshot().members.length,2);const old=store.snapshot().members.find(m=>m.userId==="member")!;state.members[1].revision="1"
 assert.equal(await store.changeRole(old,"admin"),false);assert.equal(state.members[1].role,"member");assert.equal(store.snapshot().members[1].role,"member");assert.ok(store.snapshot().error)
})
test("management verification failure retains the same invitation intent for explicit retry",async()=>{
 const {api}=fixture();const original=api.invite;let firstKey="";let currentKey=""
 api.invite=async(id,email,role,key,signal)=>{if(!firstKey)firstKey=key;currentKey=key;return original(id,email,role,key,signal)}
 const store=new TeamStore(api);await store.load("space");assert.equal(await store.invite("new@example.test","member"),false);assert.equal(store.snapshot().needsReauth,true)
 assert.equal(await store.verify("fixture-existing-password"),true);assert.equal(await store.invite("new@example.test","member"),true)
 assert.equal(currentKey,firstKey);assert.equal(store.snapshot().invitations.filter(x=>x.email==="new@example.test").length,1)
})
test("late response cannot restore another workspace's team",async()=>{
 const {api}=fixture();let release:(w:Workspace)=>void=()=>{};const get=api.workspace
 api.workspace=async(id,signal)=>id==="older"?new Promise<Workspace>(r=>{release=r}):get(id,signal)
 const store=new TeamStore(api);const older=store.load("older");await store.load("current");release({id:"older",name:"old",role:"owner",revision:"0",canConfirmFees:true,memberCount:2,restricted:false});await older
 assert.equal(store.snapshot().workspace?.id,"current")
})
test("confirmed loss of manager role clears private data even when roster refresh fails",async()=>{
 const {api,state}=fixture();const store=new TeamStore(api);await store.load("space");assert.equal(store.snapshot().invitations.length,1)
 state.role="member";api.members=async()=>{throw new Error("offline")};await store.load("space")
 assert.equal(store.snapshot().workspace?.role,"member");assert.deepEqual(store.snapshot().invitations,[]);assert.equal(store.snapshot().inviteCursor,null);assert.ok(store.snapshot().error)
})

test("team store exposes stable message descriptors for the UI", async () => {
 const {api}=fixture();const store=new TeamStore(api);await store.load("space");
 assert.equal(await store.invite("new@example.test","member"),false)
 assert.equal(store.snapshot().error?.key,"errors.reauthenticationRequired")
})
