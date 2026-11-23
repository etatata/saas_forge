import test from 'node:test'
import assert from 'node:assert/strict'
import { editTimelineSources, enableTimeline, exactAudioSource, narrationLocator, narrationRecoveryMatches } from '../src/storyboard-timeline.ts'
import type { StoryboardContent, StoryboardDocument, StoryboardCaptionAlignment, NarrationAlignmentCandidate } from '../src/storyboard-documents.ts'
import { StoryboardDocumentStore } from '../src/storyboard-document-store.ts'
import { AuthError } from '../src/auth.ts'

const file = {state:'ready',versionId:'22222222-2222-4222-8222-222222222222',sha256:'a'.repeat(64),media:{kind:'audio'}}
const profile = {skillVersionId:'11111111-1111-4111-8111-111111111111',profileKey:'product-still',digest:'b'.repeat(64)}
const legacy:StoryboardContent = {schemaVersion:1,script:'源脚本',durationMs:'3000',licenseRegion:'CN',aspectRatio:'9:16',resolution:'720p',characters:[],
  shots:[{id:'s1',title:'镜头',dialogue:'完整字幕',startMs:'0',endMs:'3000',characterIds:[],keyframeVersionId:null,voiceCharacterId:null}],
  audioTracks:[{id:'track',fileVersionId:file.versionId,startMs:'0',endMs:'3000',offsetMs:'0'}]}

test('timeline activation resolves the exact ready audio and preserves the sound of old tracks', () => {
 assert.equal(enableTimeline(legacy,profile,[]),null)
 assert.equal(enableTimeline(legacy,profile,[{...file, versionId:'other'}]),null)
 for(const bad of [{...file,sha256:null},{...file,state:'uploaded'},{...file,media:{kind:'image'}}])assert.equal(exactAudioSource(bad),null)
 const next=enableTimeline(legacy,profile,[file])!
 assert.deepEqual(next.productionProfile,profile);assert.deepEqual(next.captionCues,[])
 assert.deepEqual(next.audioTracks[0],{...legacy.audioTracks[0],role:'background_music',gainMilli:1000,fileSha256:file.sha256})
 assert.equal(legacy.schemaVersion,1);assert.equal(legacy.audioTracks[0].role,undefined)
})

test('ordinary gain edits invalidate the native plan but preserve proved cue alignment',()=>{
 const old=enableTimeline(legacy,profile,[file])!
 old.audioTracks[0].role='narration'
 old.captionCues=[{id:'one',audioTrackId:'track',startMs:'500',endMs:'2000',text:'完整字幕'}]
 old.captionAlignments=[{trackId:'track'} as StoryboardCaptionAlignment]
 const next=structuredClone(old);next.audioTracks[0].gainMilli=0
 assert.equal(editTimelineSources(old,next).captionAlignments?.length,1)
 next.audioTracks[0].startMs='1000'
 const moved=editTimelineSources(old,next)
 assert.deepEqual(moved.captionCues,[]);assert.equal(moved.captionAlignments,undefined)
 assert.equal(old.captionCues[0].startMs,'500')
 const changed=structuredClone(old);changed.shots[0].dialogue='改词'
 assert.equal(editTimelineSources(old,changed).captionAlignments,undefined)
 assert.equal(editTimelineSources(old,changed).captionCues?.length,1,'keep still-valid timing visible for manual review')
})

test('recovery requires the original target revision and the same candidate and source digest',()=>{
 const receipt={id:'board',workspaceId:'w',projectId:'p',projectRevision:'1',revision:'8',confirmed:false,digest:'0'.repeat(64),updatedAt:'',content:{...legacy,captionAlignments:[{trackId:'track',sourceRevision:'7',sourceDigest:'1'.repeat(64),candidateDigest:'2'.repeat(64)} as StoryboardCaptionAlignment]}} satisfies StoryboardDocument
 const locator={documentId:'board',sourceRevision:'7',projectRevision:'1',targetRevision:'8',trackId:'track',sourceDigest:'1'.repeat(64),candidateDigest:'2'.repeat(64)}
 assert.equal(narrationRecoveryMatches(receipt,locator),true)
 assert.equal(narrationRecoveryMatches({...receipt,revision:'9'},locator),false)
 assert.equal(narrationRecoveryMatches(receipt,{...locator,candidateDigest:'3'.repeat(64)}),false)
})

function narrationFixture() {
 const initial:StoryboardDocument={id:'board',workspaceId:'w',projectId:'p',projectRevision:'0',revision:'7',confirmed:true,digest:'1'.repeat(64),updatedAt:'',content:enableTimeline(legacy,profile,[file])!}
 initial.content.audioTracks[0].role='narration'
 const candidate:NarrationAlignmentCandidate={documentId:'board',workspaceId:'w',projectId:'p',sourceDigest:initial.digest,digest:'2'.repeat(64),fileVersionId:file.versionId,fileSha256:file.sha256,startMs:'0',endMs:'3000',offsetMs:'0',
  input:{expectedRevision:'7',expectedProjectRevision:'0',trackId:'track',transcript:'完整字幕',method:'imported_timestamps',sentences:[{startMs:'500',endMs:'2000',text:'完整字幕'}]},captionCues:[{id:'cue',audioTrackId:'track',startMs:'500',endMs:'2000',text:'完整字幕'}]}
 return {initial,candidate}
}

test('a stale narration preview loads comparison without replacing the current storyboard', async () => {
 const { initial, candidate } = narrationFixture()
 const latest = { ...initial, revision: '8', digest: 'c'.repeat(64), content: { ...initial.content, script: '协作者的修订' } }
 let head = initial
 let requests = 0
 const store = new StoryboardDocumentStore('w', 'p', {
  project: async () => ({ revision: '0' }),
  get: async () => head,
  save: async () => { assert.fail('preview cannot save') },
  confirm: async () => { assert.fail('preview cannot confirm') },
  previewNarration: async () => {
   requests++
   throw new AuthError('CONFLICT')
  },
 })
 await store.load()
 head = latest
 await store.previewNarration(candidate.input)
 assert.equal(store.snapshot().conflict?.revision, '8')
 assert.equal(store.snapshot().board?.revision, '7')
 assert.equal(store.snapshot().content.script, initial.content.script)
 await store.previewNarration(candidate.input)
 assert.equal(requests, 1)
 store.adoptServer()
 assert.equal(store.snapshot().board?.revision, '8')
 assert.equal(store.snapshot().conflict, null)
})

test('a same-revision narration conflict allows text correction and another preview', async () => {
 const { initial, candidate } = narrationFixture()
 const store = new StoryboardDocumentStore('w', 'p', {
  project: async () => ({ revision: '0' }),
  get: async () => initial,
  save: async () => { assert.fail('preview cannot save') },
  confirm: async () => { assert.fail('preview cannot confirm') },
  previewNarration: async input => {
   if (input.transcript !== candidate.input.transcript) throw new AuthError('CONFLICT')
   return candidate
  },
 })
 await store.load()
 await store.previewNarration({ ...candidate.input, transcript: '与对白不符' })
 assert.equal(store.snapshot().conflict, null)
 assert.match(store.snapshot().narrationError, /逐字一致/)
 await store.previewNarration(candidate.input)
 assert.deepEqual(store.snapshot().narrationCandidate, candidate)
})

test('unknown narration adoption after refresh confirms the original version without writing again',async()=>{
 const {initial,candidate}=narrationFixture()
 let head=initial, persisted:unknown=null, writes=0
 const recovery={workspaceId:'w',read:()=>persisted,write:(value:unknown)=>{persisted=structuredClone(value)},clear:()=>{persisted=null}}
 const api={project:async()=>({revision:'0'}),get:async()=>structuredClone(head),save:async()=>head,confirm:async()=>head,
  previewNarration:async()=>candidate,adoptNarration:async()=>{writes++;head={...initial,revision:'8',confirmed:false,content:{...initial.content,captionCues:candidate.captionCues,captionAlignments:[{trackId:'track',sourceRevision:'7',sourceDigest:initial.digest,candidateDigest:candidate.digest} as StoryboardCaptionAlignment]}};throw new Error('network unavailable')},
  version:async (revision:string)=>{if(revision!==head.revision)throw new AuthError('NOT_FOUND');return structuredClone(head)}}
 const first=new StoryboardDocumentStore('w','p',api)
 first.configureNarrationRecovery(recovery);await first.load();await first.previewNarration(candidate.input);await first.adoptNarration()
 assert.equal(writes,1);assert.ok(persisted);assert.doesNotMatch(JSON.stringify(persisted),/完整字幕/)
 assert.equal(first.snapshot().narrationPending?.targetRevision,'8');first.dispose()
 const after=new StoryboardDocumentStore('w','p',api)
 after.configureNarrationRecovery(recovery);await after.load();await after.recoverNarration()
 assert.equal(writes,1);assert.equal(persisted,null);assert.equal(after.snapshot().narrationPending,null)
 assert.equal(after.snapshot().board?.revision,'8');assert.equal(after.snapshot().board?.confirmed,false)
 assert.equal(initial.confirmed,true);assert.equal(initial.content.captionCues?.length,0)
})

test('a narration conflict retains the local board until the server version is explicitly adopted',async()=>{
 const {initial,candidate}=narrationFixture()
 const next={...initial,revision:'8',confirmed:false,digest:'d'.repeat(64),content:{...initial.content,script:'他人修订'}}
 let head=initial, persisted:unknown=null
 const store=new StoryboardDocumentStore('w','p',{
  project:async()=>({revision:'0'}),get:async()=>head,save:async()=>head,confirm:async()=>head,
  previewNarration:async()=>candidate,adoptNarration:async()=>{head=next;throw new AuthError('CONFLICT')},
 })
 store.configureNarrationRecovery({workspaceId:'w',read:()=>persisted,write:value=>{persisted=value},clear:()=>{persisted=null}})
 await store.load()
 await store.previewNarration(candidate.input)
 assert.equal(await store.adoptNarration(),false)
 assert.equal(persisted,null)
 assert.equal(store.snapshot().board?.revision,'7')
 assert.equal(store.snapshot().content.script,initial.content.script)
 assert.equal(store.snapshot().conflict?.revision,'8')
 store.adoptServer()
 assert.equal(store.snapshot().content.script,next.content.script)
})

test('missing recovery targets preserve the action only while current project access is verified',async()=>{
 const {initial,candidate}=narrationFixture()
 let persisted:unknown=narrationLocator(candidate), authorized=true
 const store=new StoryboardDocumentStore('w','p',{
  project:async()=>{if(!authorized)throw new AuthError('NOT_FOUND');return {revision:'0'}},
  get:async()=>initial,save:async()=>initial,confirm:async()=>initial,version:async()=>{throw new AuthError('NOT_FOUND')},
 })
 store.configureNarrationRecovery({workspaceId:'w',read:()=>persisted,write:value=>{persisted=value},clear:()=>{persisted=null}})
 await store.load()
 await store.recoverNarration()
 assert.ok(persisted)
 assert.equal(store.snapshot().board?.revision,'7')
 authorized=false
 await store.recoverNarration()
 assert.equal(persisted,null)
 assert.equal(store.snapshot().board,null)
 assert.equal(store.snapshot().content.script,'')
 assert.equal(store.snapshot().denied,true)
})

test('a candidate that arrives after project denial cannot restore private content',async()=>{
 const {initial,candidate}=narrationFixture()
 let respond!:(value:NarrationAlignmentCandidate)=>void
 const store=new StoryboardDocumentStore('w','p',{
  project:async()=>({revision:'0'}),get:async()=>initial,save:async()=>initial,confirm:async()=>initial,
  previewNarration:async()=>new Promise(resolve=>{respond=resolve}),
 })
 await store.load()
 const pending=store.previewNarration(candidate.input)
 store.rejectAccess(new AuthError('FORBIDDEN'))
 respond(candidate)
 await pending
 assert.equal(store.snapshot().board,null)
 assert.equal(store.snapshot().narrationCandidate,null)
 assert.equal(store.snapshot().denied,true)
})
