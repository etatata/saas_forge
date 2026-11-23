import assert from "node:assert/strict"
import test from "node:test"
import { AuthError } from "../src/auth.ts"
import { MarketingRequestStore, type MarketingRequestPort } from "../src/marketing-request-store.ts"
import type { MarketingRequestReceipt } from "../src/marketing-requests.ts"
import type { ProfileProject } from "../src/profiles.ts"

const project = (id: string): ProfileProject => ({ id, name: `项目 ${id}`, revision: "0", confirmationRequired: false, requiredConfirmations: [], selections: [] })
const receipt = (): MarketingRequestReceipt => ({ licenseRegion: "CN", workspaceId: "space", projectRef: "one", requestId: "request", videoTaskId: "task", projectRevision: "0", kind: "single", status: "awaiting_confirmation", createdAt: "2026-11-12T00:00:00Z" })
const source = { draftId: "main", revision: "1", licenseRegion: "CN" }

test("submission requires explicit project and source and duplicate clicks share one action", async () => {
  let finish: (value: MarketingRequestReceipt) => void = () => {}
  let submissions = 0
  const port: MarketingRequestPort = {
    projects: async () => ({ items: [project("one")], nextCursor: null }),
    submit: async () => { submissions++; return new Promise(resolve => { finish = resolve }) },
  }
  const store = new MarketingRequestStore("space", port)
  await store.loadProjects()
  await store.send(source)
  assert.equal(submissions, 0)
  store.selectProject("one")
  await store.send(null)
  assert.equal(submissions, 0)
  const sending = store.send(source)
  await store.send(source)
  assert.equal(submissions, 1)
  assert.equal(store.snapshot().submitting, true)
  finish(receipt())
  await sending
  assert.equal(store.snapshot().receipt?.videoTaskId, "task")
  await store.send(source)
  assert.equal(submissions, 1)
  store.dispose()
})

test("unknown results keep original project revision and key despite subsequent edits", async () => {
  const calls: { projectId: string; revision: string; key: string }[] = []
  const port: MarketingRequestPort = {
    projects: async () => ({ items: [project("one"), project("two")], nextCursor: null }),
    submit: async (_workspace, projectId, input, key) => {
      calls.push({ projectId, revision: input.revision, key })
      if (calls.length === 1) throw new TypeError("synthetic response loss")
      return { ...receipt(), projectRef: projectId }
    },
  }
  const store = new MarketingRequestStore("space", port)
  await store.loadProjects()
  store.selectProject("one")
  await store.send(source)
  assert.equal(store.snapshot().recovering, true)
  store.selectProject("two")
  store.newRequest()
  await store.send({ ...source, revision: "2" })
  assert.equal(calls.length, 2)
  assert.deepEqual(calls[1], calls[0])
  assert.equal(store.snapshot().receipt?.projectRef, "one")
  store.newRequest()
  store.selectProject("two")
  await store.send({ ...source, revision: "2" })
  assert.equal(calls.length, 3)
  assert.equal(calls[2].projectId, "two")
  assert.equal(calls[2].revision, "2")
  assert.notEqual(calls[2].key, calls[0].key)
  store.dispose()
})

test("an authoritative rejection permits corrected source under a fresh action", async () => {
  const calls: string[] = []
  const store = new MarketingRequestStore("space", {
    projects: async () => ({ items: [project("one")], nextCursor: null }),
    submit: async (_workspace, _project, _input, key) => {
      calls.push(key)
      if (calls.length === 1) throw new AuthError("CONFLICT")
      return receipt()
    },
  })
  await store.loadProjects()
  store.selectProject("one")
  await store.send(source)
  assert.equal(store.snapshot().recovering, false)
  await store.send({ ...source, revision: "2" })
  assert.notEqual(calls[1], calls[0])
  assert.equal(store.snapshot().receipt?.videoTaskId, "task")
  store.dispose()
})

test("an authentication rejection during unknown-result recovery cannot authorize a fresh request", async () => {
  const keys: string[] = []
  const store = new MarketingRequestStore("space", {
    projects: async () => ({ items: [project("one")], nextCursor: null }),
    submit: async (_workspace, _project, _input, key) => {
      keys.push(key)
      if (keys.length === 1) throw new TypeError("synthetic response loss")
      if (keys.length === 2) throw new AuthError("CSRF_REJECTED")
      return receipt()
    },
  })
  await store.loadProjects()
  store.selectProject("one")
  await store.send(source)
  await store.send(source)
  assert.equal(store.snapshot().recovering, true)
  store.newRequest()
  await store.send({ ...source, revision: "2" })
  assert.equal(keys.length, 3)
  assert.equal(keys[0], keys[1])
  assert.equal(keys[1], keys[2])
  assert.equal(store.snapshot().receipt?.videoTaskId, "task")
  store.dispose()
})

for (const malformed of [undefined, null, {}, { ...receipt(), workspaceId: "other-space" }]) {
  test(`an invalid accepted receipt retains recovery binding (${JSON.stringify(malformed)})`, async () => {
    const keys: string[] = []
    const store = new MarketingRequestStore("space", {
      projects: async () => ({ items: [project("one")], nextCursor: null }),
      submit: async (_workspace, _project, _input, key) => {
        keys.push(key)
        return keys.length === 1 ? malformed as unknown as MarketingRequestReceipt : receipt()
      },
    })
    await store.loadProjects()
    store.selectProject("one")
    await store.send(source)
    assert.equal(store.snapshot().recovering, true)
    assert.equal(store.snapshot().receipt, null)
    await store.send(source)
    assert.equal(keys.length, 2)
    assert.equal(keys[0], keys[1])
    assert.equal(store.snapshot().receipt?.videoTaskId, "task")
    store.dispose()
  })
}

test("project pagination preserves earlier choices and a late response cannot revive disposed state", async () => {
  let finish: (value: { items: ProfileProject[]; nextCursor: string | null }) => void = () => {}
  const cursors: string[] = []
  const store = new MarketingRequestStore("space", {
    projects: async (_workspace, cursor) => {
      cursors.push(cursor)
      if (!cursor) return { items: [project("one")], nextCursor: "next" }
      return new Promise(resolve => { finish = resolve })
    },
    submit: async () => receipt(),
  })
  await store.loadProjects()
  store.selectProject("one")
  const loading = store.loadProjects(true)
  store.dispose()
  finish({ items: [project("two")], nextCursor: null })
  await loading
  assert.deepEqual(cursors, ["", "next"])
  assert.deepEqual(store.snapshot().projects, [])
  assert.equal(store.snapshot().projectId, "")
  assert.equal(store.snapshot().receipt, null)
})

test('the chosen license region stays bound to the original uncertain sending action', async () => {
  const calls: {input:unknown;key:string}[]=[]
  const store=new MarketingRequestStore('space',{
    projects:async()=>({items:[project('one')],nextCursor:null}),
    submit:async(_wid,_pid,input,key)=>{calls.push({input:structuredClone(input),key});if(calls.length===1)throw new TypeError('synthetic response loss');return {...receipt(),licenseRegion:'GB'}},
  })
  await store.loadProjects();store.selectProject('one')
  const first={draftId:'main',revision:'1',licenseRegion:'GB'}
  await store.send(first);assert.equal(store.snapshot().recovering,true)
  await store.send({...first,licenseRegion:'CN'})
  assert.deepEqual(calls[0].input,first)
  assert.deepEqual(calls[1],calls[0]);assert.equal(store.snapshot().receipt?.requestId,'request')
  store.dispose()
})

test('new requests cannot send without an explicitly chosen license region',async()=>{
 let calls=0
 const store=new MarketingRequestStore('space',{projects:async()=>({items:[project('one')],nextCursor:null}),submit:async()=>{calls++;return receipt()}})
 await store.loadProjects();store.selectProject('one')
 await store.send({draftId:'main',revision:'1'});await store.send({draftId:'main',revision:'1',licenseRegion:'cn'})
 assert.equal(calls,0);store.dispose()
})

test('a failed project refresh cannot authorize a new send or expose raw transport details',async()=>{
 let fail=false;let submissions=0
 const store=new MarketingRequestStore('space',{projects:async()=>{if(fail)throw new Error('PRIVATE_SDK');return {items:[project('one')],nextCursor:null}},submit:async()=>{submissions++;return receipt()}})
 await store.loadProjects();store.selectProject('one');fail=true;await store.loadProjects();await store.send(source)
 assert.equal(submissions,0);assert.doesNotMatch(store.snapshot().projectError,/PRIVATE_SDK/)
})

test('project scope denial aborts the pending action and late receipts cannot revive it',async()=>{
 let denied=false;let release!:(value:MarketingRequestReceipt)=>void;let saved:unknown=null
 const store=new MarketingRequestStore('space',{projects:async()=>{if(denied)throw new AuthError('FORBIDDEN');return {items:[project('one')],nextCursor:null}},submit:async()=>new Promise(resolve=>{release=resolve})},()=>({workspaceId:'space',read:()=>saved,write:value=>{saved=value},clear:()=>{saved=null}}))
 await store.loadProjects();store.selectProject('one');const pending=store.send(source);denied=true;await store.loadProjects();release(receipt());await pending
 assert.equal(store.snapshot().receipt,null);assert.equal(store.snapshot().recovering,false);assert.equal(store.snapshot().submitting,false);assert.equal(saved,null)
})
