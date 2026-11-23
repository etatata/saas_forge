import assert from "node:assert/strict"
import { test } from "node:test"
import { CreativeInputStore } from "../src/creative-inputs-store.ts"
import { AuthError } from "../src/auth.ts"

const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status, headers: { "content-type": "application/json" } })
const wait = (ms: number) => new Promise(resolve => setTimeout(resolve, ms))

test('read retries preserve unsaved draft and late summary cannot authorize newer input',async()=>{
 const original=globalThis.fetch;let fail=false
 globalThis.fetch=async input=>{
  const url=String(input)
  if(url.endsWith('/creative-input-skills'))return json({items:[]})
  if(fail)throw new Error('SDK_PRIVATE_DETAILS')
  if(url.includes('/summary'))return json({revision:'1',inputReady:true})
  return json({revision:'1',mode:'guided',content:{prompt:'已保存',skillVersionId:null,attachments:[],mentions:[],preferences:{}}})
 }
 const store=new CreativeInputStore('space')
 try{await store.start();store.edit({prompt:'未保存'});fail=true;await store.start();assert.equal(store.snapshot().dirty,true);assert.equal(store.snapshot().content.prompt,'未保存');fail=false;await store.start();assert.equal(store.snapshot().content.prompt,'未保存');assert.equal(store.snapshot().dirty,true)}
 finally{store.dispose();globalThis.fetch=original}
})
test('explicit draft denial clears private input and prevents autosave',async()=>{
 const original=globalThis.fetch;let denied=false;let writes=0
 globalThis.fetch=async(input,init)=>{
  if(init?.method==='PUT')writes++
  if(denied)return json({code:'FORBIDDEN'},403)
  if(String(input).endsWith('/creative-input-skills'))return json({items:[]})
  if(String(input).includes('/summary'))return json({revision:'1',inputReady:true})
  return json({revision:'1',mode:'guided',content:{prompt:'私有正文',skillVersionId:null,attachments:[],mentions:[],preferences:{}}})
 }
 const store=new CreativeInputStore('space')
 try{await store.start();store.edit({prompt:'私有修改'});denied=true;await store.start();assert.equal(store.snapshot().content.prompt,'');assert.equal(store.snapshot().summary,null);await wait(600);assert.equal(writes,0)}finally{store.dispose();globalThis.fetch=original}
})

test("a disposed draft load cannot replace the current scope with a late failure", async () => {
  const original = globalThis.fetch
  let rejectOld: (error: Error) => void = () => {}
  let draftLoads = 0
  globalThis.fetch = async input => {
    const path = String(input)
    if (path.endsWith("/creative-drafts/main")) {
      draftLoads++
      if (draftLoads === 1) return await new Promise((_resolve, reject) => { rejectOld = reject })
      return json({ id: "main", workspaceId: "space", identityDomain: "merchant", revision: "2", schemaVersion: 1, mode: "guided", content: { prompt: "当前范围的输入", skillVersionId: null, attachments: [], mentions: [], preferences: {} }, legacyContent: null, updatedAt: "2026-11-12T00:00:00Z" })
    }
    if (path.endsWith("/creative-input-skills")) return json({ items: [] })
    return json({ revision: "2", inputReady: true })
  }
  const store = new CreativeInputStore("space")
  try {
    const oldLoad = store.start()
    store.dispose()
    await store.start()
    rejectOld(new AuthError("CREATIVE_DRAFT_UNAVAILABLE"))
    await oldLoad
    assert.equal(store.snapshot().content.prompt, "当前范围的输入")
    assert.equal(store.snapshot().revision, "2")
    assert.equal(store.snapshot().error, "")
    assert.equal(store.snapshot().unavailable, false)
  } finally {
    store.dispose()
    globalThis.fetch = original
  }
})

test("creative store keeps input locally while autosaving serially", async () => {
  const calls: { url: string, method: string, body?: string }[] = []
  const original = globalThis.fetch
  globalThis.fetch = (async (input, init) => {
    const url = String(input); calls.push({ url, method: init?.method ?? "GET", body: typeof init?.body === "string" ? init.body : undefined })
    if (url.endsWith("/creative-drafts/main") && init?.method !== "PUT") return json({ code: "NOT_FOUND" }, 404)
    if (url.endsWith("/creative-input-skills")) return json({ items: [] })
    if (url.endsWith("/csrf")) return json({ csrfToken: "csrf" })
    if (url.endsWith("/creative-drafts/main") && init?.method === "PUT") return json({ id: "main", workspaceId: "w", identityDomain: "merchant", revision: "1", mode: "guided", schemaVersion: 1, content: { prompt: "保留输入", skillVersionId: null, attachments: [], mentions: [], preferences: {} }, legacyContent: null, updatedAt: new Date().toISOString() })
    return json({ items: [] })
  }) as typeof fetch
  try {
    const store = new CreativeInputStore("w", "main")
    await store.start()
    store.edit({ prompt: "保留输入" })
    await wait(650)
    assert.equal(store.snapshot().dirty, false)
    assert.ok(calls.some(call => call.method === "PUT" && call.body?.includes("保留输入")))
    store.dispose()
  } finally { globalThis.fetch = original }
})

test("creative store keeps dirty input after a revision conflict", async () => {
  const original = globalThis.fetch
  globalThis.fetch = (async (input, init) => {
    const url = String(input)
    if (url.endsWith("/creative-drafts/main")) return init?.method === "PUT" ? json({ code: "CONFLICT" }, 409) : json({ code: "NOT_FOUND" }, 404)
    if (url.endsWith("/creative-input-skills")) return json({ items: [] })
    if (url.endsWith("/csrf")) return json({ csrfToken: "csrf" })
    return json({})
  }) as typeof fetch
  try {
    const store = new CreativeInputStore("w", "main")
    await store.start(); store.edit({ prompt: "冲突后保留" }); await wait(650)
    assert.equal(store.snapshot().dirty, true); assert.ok(store.snapshot().error)
    store.dispose()
  } finally { globalThis.fetch = original }
})

test("editing while a save is in flight keeps the newer input dirty", async () => {
  const original = globalThis.fetch
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  globalThis.fetch = (async (input, init) => {
    const url = String(input)
    if (url.endsWith("/creative-drafts/main") && init?.method !== "PUT") return json({ code: "NOT_FOUND" }, 404)
    if (url.endsWith("/creative-input-skills")) return json({ items: [] })
    if (url.endsWith("/csrf")) return json({ csrfToken: "csrf" })
    if (url.endsWith("/creative-drafts/main") && init?.method === "PUT") { await pending; return json({ id: "main", workspaceId: "w", identityDomain: "merchant", revision: "1", mode: "guided", schemaVersion: 1, content: { prompt: "第一版", skillVersionId: null, attachments: [], mentions: [], preferences: {} }, legacyContent: null, updatedAt: new Date().toISOString() }) }
    return json({})
  }) as typeof fetch
  try {
    const store = new CreativeInputStore("w", "main")
    await store.start(); store.edit({ prompt: "第一版" }); await wait(550); store.edit({ prompt: "第二版" }); release(); await wait(200)
    assert.equal(store.snapshot().content.prompt, "第二版"); assert.equal(store.snapshot().dirty, true)
    store.dispose()
  } finally { globalThis.fetch = original }
})

test('read recovery recognizes the saved draft after a lost PUT response',async()=>{
 const original=globalThis.fetch;let revision='1';let prompt='旧稿'
 globalThis.fetch=async(input,init)=>{
  const url=String(input)
  if(url.endsWith('/csrf'))return json({csrfToken:'test'})
  if(url.endsWith('/creative-input-skills'))return json({items:[]})
  if(url.includes('/summary'))return json({revision,inputReady:true})
  if(init?.method==='PUT'){const body=JSON.parse(String(init.body));revision='2';prompt=body.content.prompt;throw new TypeError('lost PUT response')}
  return json({id:'main',revision,mode:'guided',content:{prompt,skillVersionId:null,attachments:[],mentions:[],preferences:{}}})
 }
 const store=new CreativeInputStore('space')
 try{await store.start();store.edit({prompt:'已写入服务器的新稿'});await store.save();await store.start();assert.equal(store.snapshot().revision,'2');assert.equal(store.snapshot().dirty,false);assert.equal(store.snapshot().content.prompt,'已写入服务器的新稿')}finally{store.dispose();globalThis.fetch=original}
})

test("edits made during initial loading survive and save against the loaded revision",async()=>{
 const original=globalThis.fetch;let release!:(response:Response)=>void
 const loading=new Promise<Response>(resolve=>{release=resolve});const writes:Record<string,unknown>[]=[]
 const content={prompt:"服务端旧稿",skillVersionId:null,attachments:[{id:"attachment",name:"保留附件",uploadId:null,fileVersionId:null}],mentions:[],preferences:{aspectRatio:"9:16",duration:"6s"}}
 const draft={id:"main",workspaceId:"space",identityDomain:"merchant",revision:"7",schemaVersion:1,mode:"guided",content,legacyContent:null,updatedAt:"2026-11-16T00:00:00Z"}
 globalThis.fetch=async(input,init)=>{
  const path=String(input)
  if(path.endsWith('/creative-input-skills'))return json({items:[]})
  if(path.endsWith('/csrf'))return json({csrfToken:'synthetic-csrf'})
  if(path.endsWith('/creative-drafts/main')){
   if(init?.method==='PUT'){const body=JSON.parse(String(init.body));writes.push(body);return json({...draft,...body,revision:'8'})}
   return loading
  }
  return json({code:'SERVICE_UNAVAILABLE'},503)
 }
 const store=new CreativeInputStore('space')
 try{
  const started=store.start();store.edit({prompt:'加载期间的新输入'});store.setMode('advanced')
  await wait(650);assert.equal(writes.length,0,'cannot write revision zero before the existing draft is known')
  release(json(draft));await started
  assert.equal(store.snapshot().content.prompt,'加载期间的新输入');assert.equal(store.snapshot().mode,'advanced');assert.equal(store.snapshot().dirty,true)
  assert.deepEqual(store.snapshot().content.attachments,content.attachments);assert.deepEqual(store.snapshot().content.preferences,content.preferences)
  await store.save();assert.deepEqual(writes,[{expectedRevision:'7',mode:'advanced',content:{...content,prompt:'加载期间的新输入'}}]);assert.equal(store.snapshot().revision,'8');assert.equal(store.snapshot().dirty,false)
 }finally{store.dispose();globalThis.fetch=original}
})

test("a failed initial read cannot autosave against an unknown revision",async()=>{
 const original=globalThis.fetch;let writes=0
 globalThis.fetch=async(input,init)=>{const path=String(input);if(path.endsWith('/creative-input-skills'))return json({items:[]});if(path.endsWith('/csrf'))return json({csrfToken:'synthetic-csrf'});if(init?.method==='PUT'){writes++;return json({code:'CONFLICT'},409)}return json({code:'SERVICE_UNAVAILABLE'},503)}
 const store=new CreativeInputStore('space')
 try{await store.start();store.edit({prompt:'读取失败后仍保留的新输入'});await wait(650);assert.equal(writes,0);assert.equal(store.snapshot().content.prompt,'读取失败后仍保留的新输入');assert.equal(store.snapshot().dirty,true);assert.ok(store.snapshot().error,'unknown-revision edits must keep the load failure visible')}finally{store.dispose();globalThis.fetch=original}
})

for (const useServer of [true, false]) test(`initial edits still require an explicit choice after a later revision conflict (${useServer ? 'server' : 'local'})`, async () => {
  const original = globalThis.fetch
  let release!: (response: Response) => void
  let draft = { id: 'main', workspaceId: 'space', identityDomain: 'merchant', revision: '7', schemaVersion: 1, mode: 'guided', content: { prompt: '服务端旧稿', skillVersionId: null, attachments: [], mentions: [], preferences: {} }, legacyContent: null, updatedAt: '2026-11-16T00:00:00Z' }
  const loading = new Promise<Response>(resolve => { release = resolve })
  let initial = true
  const writes: Record<string, unknown>[] = []
  globalThis.fetch = async (input, init) => {
    const path = String(input)
    if (path.endsWith('/creative-input-skills')) return json({ items: [] })
    if (path.endsWith('/csrf')) return json({ csrfToken: 'synthetic-csrf' })
    if (path.includes('/summary')) return json({ revision: draft.revision, inputReady: true })
    if (init?.method === 'PUT') { const body = JSON.parse(String(init.body)); writes.push(body); draft = { ...draft, ...body, revision: '9' }; return json(draft) }
    if (initial) { initial = false; return loading }
    return json(draft)
  }
  const store = new CreativeInputStore('space')
  try {
    const started = store.start(); store.edit({ prompt: '本地新输入' }); release(json(draft)); await started
    draft = { ...draft, revision: '8', content: { ...draft.content, prompt: '另一页面的新稿' } }
    await store.start(); await wait(550)
    assert.equal(store.snapshot().content.prompt, '本地新输入')
    assert.equal(store.snapshot().conflict?.revision, '8')
    assert.equal(writes.length, 0, 'read recovery cannot overwrite the newer server revision')
    store.resolveConflict(useServer)
    await wait(550)
    assert.equal(writes.length, 0, 'keeping local edits requires explicit save after comparison')
    if (useServer) {
      await store.start()
      assert.equal(store.snapshot().content.prompt, '另一页面的新稿')
      assert.equal(store.snapshot().dirty, false)
    } else {
      await store.save()
      assert.equal(writes[0]?.expectedRevision, '8')
      assert.equal((writes[0]?.content as { prompt: string }).prompt, '本地新输入')
    }
  } finally { store.dispose(); globalThis.fetch = original }
})

test('initial edits cleared by denial cannot return after access recovery', async () => {
  const original = globalThis.fetch
  let denied = true
  let release!: (response: Response) => void
  const loading = new Promise<Response>(resolve => { release = resolve })
  const draft = { id: 'main', workspaceId: 'space', identityDomain: 'merchant', revision: '1', schemaVersion: 1, mode: 'guided', content: { prompt: '重新授权后的服务器草稿', skillVersionId: null, attachments: [], mentions: [], preferences: {} }, legacyContent: null, updatedAt: '2026-11-16T00:00:00Z' }
  globalThis.fetch = async input => {
    const path = String(input)
    if (path.endsWith('/creative-input-skills')) return json({ items: [] })
    if (path.includes('/summary')) return json({ revision: '1', inputReady: true })
    return denied ? loading : json(draft)
  }
  const store = new CreativeInputStore('space')
  try {
    const started = store.start(); store.edit({ prompt: '必须清理的私有输入' }); store.setMode('advanced')
    assert.equal(store.snapshot().content.prompt, '必须清理的私有输入')
    release(json({ code: 'FORBIDDEN' }, 403)); await started
    assert.equal(store.snapshot().content.prompt, ''); assert.equal(store.snapshot().denied, true)
    store.edit({ prompt: '失权后不能输入' }); assert.equal(store.snapshot().content.prompt, '')
    denied = false; await store.start()
    assert.equal(store.snapshot().content.prompt, '重新授权后的服务器草稿')
    assert.equal(store.snapshot().mode, 'guided'); assert.equal(store.snapshot().dirty, false)
  } finally { store.dispose(); globalThis.fetch = original }
})

// A profile key belongs to an exact skill version; changing Skill must not silently carry it across.
test("switching Skill removes its old explicit production profile while preserving input candidates", async () => {
 const original=globalThis.fetch
 globalThis.fetch=async input => String(input).endsWith('/creative-input-skills') ? json({items:[]}) : String(input).includes('/summary') ? json({revision:'1',inputReady:true}) : json({revision:'1',mode:'guided',content:{prompt:'候选描述',skillVersionId:'old-version',productionProfileKey:'product-still',attachments:[],mentions:[],preferences:{resolution:'720p'}}})
 const store=new CreativeInputStore('space')
 try {
  await store.start(); store.selectSkill(null)
  assert.equal(store.snapshot().content.skillVersionId,null)
  assert.equal(store.snapshot().content.productionProfileKey,undefined)
  assert.equal(store.snapshot().content.prompt,'候选描述')
  assert.deepEqual(store.snapshot().content.preferences,{resolution:'720p'})
 } finally {store.dispose();globalThis.fetch=original}
})
