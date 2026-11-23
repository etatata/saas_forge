import assert from 'node:assert/strict'
import test from 'node:test'
import { ProjectListStore } from '../src/project-list-store.ts'
import { AuthError } from '../src/auth.ts'
import type { ProfileProject } from '../src/profiles.ts'
const project={id:'p',name:'合成项目',revision:'1',confirmationRequired:false} as ProfileProject
test('failed initial read is not empty; retry, filtering and failed refresh keep distinct states',async()=>{
 let fail=true
 const store=new ProjectListStore('w',async()=>{if(fail)throw new Error('PRIVATE_SDK');return {items:[project],nextCursor:null}})
 await store.load();assert.equal(store.snapshot().loaded,false);assert.ok(store.snapshot().error);assert.doesNotMatch(store.snapshot().error,/PRIVATE_SDK/)
 fail=false;await store.load();assert.equal(store.snapshot().loaded,true);assert.equal(store.snapshot().items[0].name,'合成项目')
 store.search('无匹配');assert.equal(store.snapshot().query,'无匹配');fail=true;await store.load();assert.equal(store.snapshot().stale,true);assert.equal(store.snapshot().items.length,1)
})
test('revocation hides prior projects and a superseded read cannot restore them',async()=>{
 let call=0;let release!:(value:{items:ProfileProject[];nextCursor:null})=>void
 const store=new ProjectListStore('w',async()=>{call++;if(call===1)return {items:[project],nextCursor:null};if(call===2)return new Promise(resolve=>{release=resolve});throw new AuthError('FORBIDDEN')})
 await store.load();const old=store.load();await store.load();release({items:[project],nextCursor:null});await old
 assert.equal(store.snapshot().items.length,0);assert.equal(store.snapshot().denied,true);assert.equal(store.snapshot().loaded,false)
})
