import test from 'node:test'
import assert from 'node:assert/strict'
import { ProjectLicenseReviewStore } from '../src/project-license-review.ts'
import type { components } from '../src/schema.d.ts'
type Status=components['schemas']['ProjectLicenses']
const status=():Status=>({projectId:'p',projectRevision:'0',requirements:[{subjectType:'file',subjectId:'image',purpose:'marketing',region:'CN',sources:['manual','storyboard']}],requirementsDigest:'a'.repeat(64),latestCheck:null,state:'none'})
test('manual removal requires explicit review and preserves a remaining automatic source',async()=>{
 const current=status();let calls=0
 const store=new ProjectLicenseReviewStore('w','p',{get:async()=>structuredClone(current),remove:async input=>{
  calls++;assert.deepEqual(input,{subjectType:'file',subjectId:'image',purpose:'marketing',region:'CN'})
  current.requirements[0]={...current.requirements[0],sources:['storyboard']};return structuredClone(current)
 }})
 await store.load();store.review(current.requirements[0]);await store.remove();assert.equal(calls,0)
 store.acknowledge(true);await store.remove();assert.equal(calls,1)
 assert.deepEqual(store.snapshot().status?.requirements[0].sources,['storyboard'])
 assert.equal(store.snapshot().review,null);assert.ok(store.snapshot().notice)
 store.review({...current.requirements[0],sources:['manual']});store.acknowledge(true);await store.remove();assert.equal(calls,1,'caller-provided sources cannot make an automatic row removable')
})
test('an unknown removal result prevents blind retry and requires refreshing current sources',async()=>{
 const current=status();let calls=0
 const store=new ProjectLicenseReviewStore('w','p',{get:async()=>structuredClone(current),remove:async()=>{calls++;current.requirements[0]={...current.requirements[0],sources:['storyboard']};throw new Error('synthetic connection lost after submit')}})
 await store.load();store.review(current.requirements[0]);store.acknowledge(true);await store.remove()
 assert.equal(calls,1);assert.equal(store.snapshot().available,false);assert.ok(store.snapshot().error)
 await store.remove();assert.equal(calls,1)
 await store.load();assert.equal(store.snapshot().available,true);assert.equal(store.snapshot().review,null)
 assert.deepEqual(store.snapshot().status?.requirements[0].sources,['storyboard'])
})

test('denied license reads clear private requirements and pending review',async()=>{
 const {AuthError}=await import('../src/auth.ts');let denied=false
 const store=new ProjectLicenseReviewStore('w','p',{get:async()=>{if(denied)throw new AuthError('FORBIDDEN');return status()},remove:async()=>status()})
 await store.load();store.review(status().requirements[0]);denied=true;await store.load()
 assert.equal(store.snapshot().status,null);assert.equal(store.snapshot().review,null)
})

test('denied removal notifies the owning storyboard to clear its detail',async()=>{
 const {AuthError}=await import('../src/auth.ts');let notifications=0
 const store=new ProjectLicenseReviewStore('w','p',{get:async()=>status(),remove:async()=>{throw new AuthError('FORBIDDEN')}},()=>{notifications++;return true})
 await store.load();store.review(status().requirements[0]);store.acknowledge(true);await store.remove()
 assert.equal(notifications,1);assert.equal(store.snapshot().status,null);assert.equal(store.snapshot().review,null)
})
