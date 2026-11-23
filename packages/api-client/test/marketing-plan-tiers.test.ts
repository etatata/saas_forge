import assert from 'node:assert/strict'
import test from 'node:test'
import { marketingPlanTierOptions } from '../src/marketing-plan-tiers.ts'
import type { TierRelease } from '../src/tier-pricing.ts'
const tier=(id:string,capabilityCode:string,state:TierRelease['state']='published'):TierRelease=>({id:'release-'+id,capabilityId:'cap-'+id,tierId:id,tierVersionId:'tv-'+id,priceVersionId:'pv-'+id,revision:'1',state,draft:{capabilityCode,capabilityName:capabilityCode,capabilitySpec:{},tierCode:id,tierName:id,unit:'request',tierSpec:{},creditsPerUnit:'10',models:[{provider:'synthetic',model:'synthetic',accountRef:'synthetic-only',region:'cn-beijing',priority:0,verificationId:'synthetic-verification'}]},missing:[],margin:null,costVerified:true,publishedAt:state==='published'?'2026-11-13T00:00:00Z':null,createdAt:'2026-11-13T00:00:00Z'})
test('marketing stage choices exclude other declared capabilities even with the same unit',()=>{
 const items=[tier('script','script.generate'),tier('keyframe','image.generate'),tier('video','video.image_to_video'),tier('voice','speech.synthesize'),tier('unpublished','script.generate','draft')]
 const declared=['script.generate','image.generate','video.image_to_video','speech.synthesize']
 for(const stage of ['script','keyframe','video','voice'] as const){assert.deepEqual(marketingPlanTierOptions(stage,declared,items).map(x=>x.tierId),[stage])}
 assert.deepEqual(marketingPlanTierOptions('script',['video.image_to_video'],items),[])
 const newer=tier('draft-head','video.image_to_video','draft');newer.published=tier('prior','script.generate')
 assert.deepEqual(marketingPlanTierOptions('script',declared,[newer]).map(x=>x.tierId),['prior'])
})
