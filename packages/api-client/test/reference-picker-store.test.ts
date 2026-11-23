import test from 'node:test'
import assert from 'node:assert/strict'
import { ReferencePickerStore } from '../src/reference-picker-store.ts'
const wid='11111111-1111-4111-8111-111111111111', id='22222222-2222-4222-8222-222222222222', version='33333333-3333-4333-8333-333333333333'
function response(value:unknown,status=200){return new Response(JSON.stringify(value),{status,headers:{'Content-Type':'application/json'}})}
const profile=(v=version)=>({id,workspaceId:wid,kind:'product',name:'同名商品',revision:'2',currentVersion:{id:v,profileId:id,revision:'2',schemaVersion:2,data:{name:'同名商品'},files:[]}})
test('selection retains exact old version across new search heads and only checks on apply',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);let head=version;const calls:string[]=[]
 globalThis.fetch=async (url,options)=>{assert.ok(!options?.method||options.method==='GET');const path=String(url);calls.push(path);return path.includes('reference-selection-check')?response({kind:'product',id,versionId:version,purpose:'facts',region:'CN',name:'同名商品',available:true,reason:''}):response({items:[profile(head)],nextCursor:null})}
 const store=new ReferencePickerStore(wid,'facts');await store.load('product','同名');store.toggle(store.snapshot().items[0]);head='44444444-4444-4444-8444-444444444444';await store.load('product','同名')
 const selected=await store.confirm('CN');assert.equal(selected?.[0].versionId,version);assert.ok(calls.at(-1)?.includes(`versionId=${version}`));assert.equal(store.snapshot().selected.length,1);store.dispose()
})
test('a revoked exact selection remains visible and cannot apply or substitute the current head',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old)
 globalThis.fetch=async url=>String(url).includes('reference-selection-check')?response({kind:'product',id,versionId:version,purpose:'facts',region:'CN',name:'',available:false,reason:'许可已撤销'}):response({items:[profile()],nextCursor:null})
 const store=new ReferencePickerStore(wid,'facts');await store.load('product','');store.toggle(store.snapshot().items[0]);assert.equal(await store.confirm('CN'),null);assert.equal(store.snapshot().selected[0].versionId,version);assert.match(store.snapshot().error,/许可已撤销/);store.dispose()
})
test('failed search preserves same-context query and selection while denied scope clears them',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);let mode='ok'
 globalThis.fetch=async()=>{if(mode==='failure')throw Error('synthetic');if(mode==='denied')return response({code:'FORBIDDEN'},403);return response({items:[profile()],nextCursor:null})}
 const store=new ReferencePickerStore(wid,'facts');await store.load('product','咖啡');store.toggle(store.snapshot().items[0]);mode='failure';await store.load('product','咖啡');assert.equal(store.snapshot().query,'咖啡');assert.equal(store.snapshot().selected.length,1);assert.notEqual(store.snapshot().error,'');mode='denied';await store.load('product','咖啡');assert.equal(store.snapshot().selected.length,0);assert.equal(store.snapshot().items.length,0);assert.equal(store.snapshot().denied,true);store.dispose()
})
test('disposed picker ignores late source and apply responses',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);let resolve!:(r:Response)=>void;globalThis.fetch=()=>new Promise(r=>resolve=r)
 const store=new ReferencePickerStore(wid,'facts');const load=store.load('product','old');store.dispose();resolve(response({items:[profile()],nextCursor:null}));await load;assert.equal(store.snapshot().items.length,0);assert.equal(store.snapshot().selected.length,0)
})
test('picker can reactivate after a development lifecycle cleanup without losing the supplied candidates',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);globalThis.fetch=async()=>response({items:[profile()],nextCursor:null})
 const initial={kind:'product' as const,id,versionId:version,name:'历史候选',revision:'1',state:'ready'}
 const store=new ReferencePickerStore(wid,'facts',[initial]);store.dispose();store.activate([initial]);await store.load('product','');assert.equal(store.snapshot().selected[0].versionId,version);assert.equal(store.snapshot().items.length,1);store.dispose()
})
test('editing search supersedes old reads before the debounce starts another request',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);let resolve!:(r:Response)=>void;globalThis.fetch=()=>new Promise(r=>resolve=r)
 const store=new ReferencePickerStore(wid,'facts');const pending=store.load('product','old');store.search('product','new');resolve(response({items:[profile()],nextCursor:null}));await pending;assert.equal(store.snapshot().query,'new');assert.equal(store.snapshot().items.length,0);assert.equal(store.snapshot().loading,true);store.dispose()
})
test('upload retry keeps its original intent and never auto-selects a technically ready file',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);let attempts=0;const keys:string[]=[]
 const ready={id,workspaceId:wid,fileId:'44444444-4444-4444-8444-444444444444',versionId:version,name:'test.png',state:'ready',organizationRevision:'1',media:{kind:'image'}}
 globalThis.fetch=async(url,options)=>{const path=String(url);if(path.endsWith('/csrf'))return response({csrfToken:'synthetic-only'});if(options?.method==='POST'&&path.endsWith('/uploads')){keys.push((options.headers as Record<string,string>)['Idempotency-Key']);return response({...ready,state:'awaiting_upload'})}if(options?.method==='PUT'){if(++attempts===1)throw Error('synthetic upload transport');return new Response(null,{status:204})}if(path.endsWith('/complete'))return response(ready);return response({items:[ready],nextCursor:null})}
 const store=new ReferencePickerStore(wid,'first_frame');await store.upload(new File(['synthetic-media'],'test.png',{type:'image/png'}));assert.equal(store.snapshot().uploadRetryAvailable,true);assert.doesNotMatch(store.snapshot().notice,/正在上传/);await store.retryUpload();assert.deepEqual(keys,[keys[0],keys[0]]);assert.equal(store.snapshot().selected.length,0);assert.equal(store.snapshot().uploadRetryAvailable,false);store.dispose()
})

test('clearing all facts candidates can apply an explicit empty selection',async t=>{
 const old=globalThis.fetch;t.after(()=>globalThis.fetch=old);globalThis.fetch=async()=>response({items:[profile()],nextCursor:null})
 const store=new ReferencePickerStore(wid,'facts');await store.load('product','');store.toggle(store.snapshot().items[0]);store.remove(`product:${id}:${version}`);assert.deepEqual(await store.confirm('CN'),[]);store.dispose()
})
