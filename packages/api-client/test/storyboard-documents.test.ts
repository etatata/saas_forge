import test from 'node:test'
import assert from 'node:assert/strict'
import { StoryboardDocumentStore, emptyStoryboard } from '../src/storyboard-document-store.ts'
import type { StoryboardDocument, StoryboardContent } from '../src/storyboard-documents.ts'
import { AuthError } from '../src/auth.ts'
const doc = ():StoryboardDocument => ({id:'board',workspaceId:'w',projectId:'p',revision:'1',projectRevision:'0',confirmed:false,digest:'a'.repeat(64),content:{...emptyStoryboard(),script:'服务器脚本'},updatedAt:'2026-11-12T00:00:00Z'})
test('schema-2 caption and audio edits survive a 409 without overwriting the old confirmed source',async()=>{
 const server=doc();server.confirmed=true
 const content:StoryboardContent={...emptyStoryboard(),schemaVersion:2,script:'字幕与音轨',durationMs:'3000',
  productionProfile:{skillVersionId:'11111111-1111-4111-8111-111111111111',profileKey:'product-still',digest:'b'.repeat(64)},
  audioTracks:[{id:'voice',fileVersionId:'22222222-2222-4222-8222-222222222222',fileSha256:'c'.repeat(64),role:'narration',gainMilli:800,startMs:'0',endMs:'3000',offsetMs:'500'}],
  captionCues:[{id:'cue',audioTrackId:'voice',startMs:'200',endMs:'2400',text:'独立字幕'}]}
 let conflicts=true
 const store=new StoryboardDocumentStore('w','p',{project:async()=>({revision:'0'}),get:async()=>structuredClone(server),
  save:async input=>{assert.deepEqual(input.content,content);if(conflicts)throw new AuthError('CONFLICT');return {...server,revision:'2',confirmed:false,content:structuredClone(input.content)}},confirm:async()=>server})
 await store.load();store.edit(structuredClone(content));await store.save()
 assert.deepEqual(store.snapshot().content,content);assert.equal(store.snapshot().dirty,true)
 assert.equal(store.snapshot().conflict?.content.schemaVersion,1);assert.equal(store.snapshot().board?.confirmed,true)
 conflicts=false;await store.save()
 assert.equal(store.snapshot().board?.revision,'2');assert.deepEqual(store.snapshot().board?.content,content)
 assert.equal(server.content.schemaVersion,1);assert.equal(server.confirmed,true)
})
test('failed refresh preserves unsaved storyboard without leaking transport errors',async()=>{
 let fail=false
 const store=new StoryboardDocumentStore('w','p',{project:async()=>{if(fail)throw new Error('SDK_PRIVATE_DETAILS');return {revision:'0'}},get:async()=>doc(),save:async()=>doc(),confirm:async()=>doc()})
 await store.load();store.edit({...store.snapshot().content,script:'未保存脚本'});fail=true;await store.load()
 assert.equal(store.snapshot().content.script,'未保存脚本');assert.equal(store.snapshot().dirty,true)
 assert.doesNotMatch(store.snapshot().error,/SDK_PRIVATE_DETAILS/)
 fail=false;await store.load();assert.equal(store.snapshot().content.script,'未保存脚本');assert.equal(store.snapshot().dirty,true)
})
test('object denial clears storyboard and conflict while late writes cannot restore them',async()=>{
 let denied=false;let release!:(value:StoryboardDocument)=>void
 const store=new StoryboardDocumentStore('w','p',{project:async()=>{if(denied)throw new AuthError('NOT_FOUND');return {revision:'0'}},get:async()=>doc(),save:async()=>new Promise(resolve=>{release=resolve}),confirm:async()=>doc()})
 await store.load();store.edit({...store.snapshot().content,script:'私有编辑'});const pending=store.save();denied=true;await store.load();release(doc());await pending
 assert.equal(store.snapshot().content.script,'');assert.equal(store.snapshot().board,null);assert.equal(store.snapshot().conflict,null)
 assert.equal(store.snapshot().available,false);assert.equal(store.snapshot().dirty,false)
})
test('a conflicting save keeps local changes and exposes a separately fetched server revision',async()=>{
 const server=doc();let written=false
 const store=new StoryboardDocumentStore('w','p',{project:async()=>({revision:'0'}),get:async()=>structuredClone(server),save:async()=>{written=true;server.revision='2';server.content.script='他人修改';throw new AuthError('CONFLICT')},confirm:async()=>{server.confirmed=true;return structuredClone(server)}})
 await store.load();store.edit({...store.snapshot().content,script:'本地修改'});await store.save()
 assert.equal(written,true);assert.equal(store.snapshot().content.script,'本地修改');assert.equal(store.snapshot().board?.revision,'1');assert.equal(store.snapshot().conflict?.content.script,'他人修改');assert.equal(store.snapshot().dirty,true)
 await store.confirm();assert.equal(server.confirmed,false)
 store.adoptServer();assert.equal(store.snapshot().content.script,'他人修改');assert.equal(store.snapshot().board?.revision,'2');assert.equal(store.snapshot().dirty,false)
})
test('edits made while saving remain unsaved and cannot be implicitly confirmed',async()=>{
 let release:(value:StoryboardDocument)=>void=()=>{};const server=doc()
 const store=new StoryboardDocumentStore('w','p',{project:async()=>({revision:'0'}),get:async()=>structuredClone(server),save:async input=>{server.content=structuredClone(input.content);server.revision='2';return new Promise(resolve=>{release=resolve})},confirm:async()=>{server.confirmed=true;return structuredClone(server)}})
 await store.load();store.edit({...store.snapshot().content,script:'提交中的脚本'});const saving=store.save();store.edit({...store.snapshot().content,script:'之后的修改'});release(structuredClone(server));await saving
 assert.equal(store.snapshot().board?.content.script,'提交中的脚本');assert.equal(store.snapshot().content.script,'之后的修改');assert.equal(store.snapshot().dirty,true);await store.confirm();assert.equal(server.confirmed,false)
})

test('effect cleanup and activation reload the board without accepting an older response',async()=>{
 let stale:(value:{revision:string})=>void=()=>{};let calls=0
 const store=new StoryboardDocumentStore('w','p',{project:async()=>++calls===1?new Promise(resolve=>{stale=resolve}):{revision:'2'},get:async()=>doc(),save:async()=>doc(),confirm:async()=>doc()})
 const old=store.load();store.dispose();store.activate();await store.load();stale({revision:'1'});await old
 assert.equal(store.snapshot().loading,false);assert.equal(store.snapshot().available,true);assert.equal(store.snapshot().projectRevision,'2')
})

test('adopting a conflicting storyboard preserves the fresh project revision for a new save', async () => {
 const server=doc();let projectRevision='0';let writes=0
 const store=new StoryboardDocumentStore('w','p',{
  project:async()=>({revision:projectRevision}),get:async()=>structuredClone(server),
  save:async input=>{
   writes++
   if(writes===1){projectRevision='3';throw new AuthError('CONFLICT')}
   assert.equal(input.expectedProjectRevision,'3','recovery must use the current project, not the historical storyboard project revision')
   server.revision='2';server.projectRevision=input.expectedProjectRevision;server.content=structuredClone(input.content)
   return structuredClone(server)
  },confirm:async()=>doc(),
 })
 await store.load();store.edit({...store.snapshot().content,script:'本地保留'});await store.save()
 assert.equal(store.snapshot().content.script,'本地保留');assert.equal(store.snapshot().projectRevision,'3')
 store.adoptServer();store.edit({...store.snapshot().content,script:'核对后重新编辑'});await store.save()
 assert.equal(writes,2);assert.equal(store.snapshot().error,'');assert.equal(store.snapshot().dirty,false)
 assert.equal(store.snapshot().board?.projectRevision,'3')
})

test('a first storyboard save recovers a newer project even while no server storyboard exists', async () => {
 let projectRevision='0';let writes=0;let saved:StoryboardDocument|null=null
 const store=new StoryboardDocumentStore('w','p',{
  project:async()=>({revision:projectRevision}),get:async()=>{if(!saved)throw new AuthError('NOT_FOUND');return structuredClone(saved)},
  save:async input=>{
   writes++
   if(writes===1){projectRevision='1';throw new AuthError('CONFLICT')}
   assert.equal(input.expectedProjectRevision,'1');assert.equal(input.expectedRevision,'0')
   saved={...doc(),projectRevision:'1',content:structuredClone(input.content)};return saved
  },confirm:async()=>doc(),
 })
 await store.load();store.edit({...store.snapshot().content,script:'不能因项目变更丢失的首份分镜'});await store.save()
 assert.equal(store.snapshot().content.script,'不能因项目变更丢失的首份分镜');assert.equal(store.snapshot().dirty,true)
 await store.save();assert.equal(writes,2);assert.equal(store.snapshot().error,'');assert.equal(store.snapshot().dirty,false)
})

test('missing history does not erase the accessible current storyboard or unsaved input',async()=>{
 const store=new StoryboardDocumentStore('w','p',{project:async()=>({revision:'0'}),get:async()=>doc(),save:async()=>doc(),confirm:async()=>doc()})
 await store.load();store.edit({...store.snapshot().content,script:'仍可访问的未保存脚本'})
 assert.equal(store.rejectAccess(new AuthError('NOT_FOUND'),false),false)
 assert.equal(store.snapshot().content.script,'仍可访问的未保存脚本');assert.equal(store.snapshot().dirty,true)
})

test('storyboard carries current quote scopes and clears them on failed refresh or lost access',async()=>{
 const review={status:'checked' as const,scopes:[{requestId:'request',videoTaskId:'task',stage:'script',kind:'stage' as const,quoteId:'quote',projectRevision:'0',reasons:['project_revision' as const]}]}
 let failure:Error|null=null
 const store=new StoryboardDocumentStore('w','p',{project:async()=>{if(failure)throw failure;return {revision:'1',quoteReview:review}},get:async()=>doc(),save:async()=>doc(),confirm:async()=>doc()})
 await store.load()
 assert.deepEqual(Reflect.get(store.snapshot(),'quoteReview'),review)
 store.edit({...store.snapshot().content,script:'保留的编辑'})
 failure=new Error('read unavailable');await store.load()
 assert.equal(Reflect.get(store.snapshot(),'quoteReview'),null,'failed refresh must not claim quotes were checked')
 assert.equal(store.snapshot().content.script,'保留的编辑')
 failure=null;await store.load();assert.deepEqual(Reflect.get(store.snapshot(),'quoteReview'),review)
 failure=new AuthError('NOT_FOUND');await store.load()
 assert.equal(Reflect.get(store.snapshot(),'quoteReview'),null)
 assert.equal(store.snapshot().content.script,'')
})

test('a saved revision refreshes quote scopes without replacing later local edits or its success receipt',async()=>{
 let review={status:'checked' as const,scopes:[{requestId:'request',videoTaskId:'task',stage:'production',kind:'marketing_increment' as const,quoteId:'expired',projectRevision:'0',reasons:['expired' as const]}]}
 const store=new StoryboardDocumentStore('w','p',{project:async()=>({revision:'0',quoteReview:review}),get:async()=>doc(),save:async()=>{review={...review,scopes:[]};return {...doc(),revision:'2'}},confirm:async()=>doc()})
 await store.load();store.edit({...store.snapshot().content,script:'新的分镜'})
 await store.save()
 assert.deepEqual(Reflect.get(store.snapshot(),'quoteReview'),{status:'checked',scopes:[]})
 assert.match(store.snapshot().notice,/已保存/)
 assert.equal(store.snapshot().board?.revision,'2')
})

test('conflict refresh removes checked quote hints if the project query fails',async()=>{
 let fail=false
 const review={status:'checked' as const,scopes:[]}
 const store=new StoryboardDocumentStore('w','p',{project:async()=>{if(fail)throw new AuthError('ASSET_VALIDATION_UNAVAILABLE');return {revision:'0',quoteReview:review}},get:async()=>doc(),save:async()=>{fail=true;throw new AuthError('CONFLICT')},confirm:async()=>doc()})
 await store.load();store.edit({...store.snapshot().content,script:'保留编辑'});await store.save()
 assert.equal(Reflect.get(store.snapshot(),'quoteReview'),null)
 assert.equal(store.snapshot().content.script,'保留编辑')
})
