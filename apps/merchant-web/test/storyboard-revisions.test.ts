import test from 'node:test'
import assert from 'node:assert/strict'
import { storyboardCharacterChoices, storyboardChanges } from '../components/creative/storyboard-revisions.ts'
import type { Character } from '../../../packages/api-client/src/characters.ts'
import type { StoryboardContent } from '../../../packages/api-client/src/storyboard-documents.ts'

const character:Character={id:'role',name:'新版名称',revision:'2',currentVersion:{id:'role-v2',revision:'2',name:'新版名称',imageFileVersionId:'image-v2',voiceFileVersionId:null,createdAt:'2026-11-13T00:00:00Z'},licenses:[]}
const content=():StoryboardContent=>({licenseRegion:'CN',schemaVersion:1,script:'原脚本',durationMs:'3000',aspectRatio:'9:16',resolution:'720p',characters:[{id:'role',versionId:'role-v1'},{id:'second',versionId:'second-v1'}],audioTracks:[{id:'track',fileVersionId:'audio-v1',startMs:'0',endMs:'3000',offsetMs:'0'}],shots:[{id:'shot',title:'商品',startMs:'0',endMs:'3000',dialogue:'原对白',characterIds:['role','second'],voiceCharacterId:'role',keyframeVersionId:'image-v1'}]})

test('selected historical character versions remain explicit when the catalog changes or omits them',()=>{
 const choices=storyboardCharacterChoices([character],content().characters)
 const old=choices.find(item=>item.id==='role')!
 assert.equal(old.selected,true);assert.equal(old.versionId,'role-v1');assert.equal(old.currentVersionId,'role-v2')
 assert.match(old.label,/已选历史版本.*role-v1/);assert.doesNotMatch(old.label,/· 版本 2/)
 const absent=choices.find(item=>item.id==='second')!
 assert.equal(absent.selected,true);assert.equal(absent.versionId,'second-v1');assert.equal(absent.currentVersionId,null);assert.match(absent.label,/当前列表/)
 assert.equal(content().characters[0].versionId,'role-v1')
 const fresh=storyboardCharacterChoices([character],[])[0]
 assert.equal(fresh.selected,false);assert.equal(fresh.versionId,'role-v2');assert.match(fresh.label,/新版名称 · 版本 2/)
})
test('revision impact identifies precise replaced references and timeline edits without mutating historical input',()=>{
 const old=content();const frozen=structuredClone(old);const next=content()
 next.script='新脚本';next.characters[0].versionId='role-v2';next.shots[0].dialogue='新对白';next.shots[0].keyframeVersionId='image-v2';next.shots[0].voiceCharacterId=null;next.audioTracks[0].fileVersionId='audio-v2';next.audioTracks[0].offsetMs='100'
 const changes=storyboardChanges(old,next).join('\n')
 for(const label of ['脚本','角色版本','对白','关键帧','配音角色','音轨 1','文件','偏移'])assert.ok(changes.includes(label),`missing ${label}`)
 assert.deepEqual(old,frozen)
})
test('selection order alone is not a changed reference; added and removed structures remain visible',()=>{
 const old=content();const reordered=content();reordered.characters.reverse();reordered.shots[0].characterIds.reverse()
 assert.deepEqual(storyboardChanges(old,reordered),[])
 const next=content();next.shots=[];next.audioTracks=[];next.characters=[]
 const changes=storyboardChanges(old,next).join('\n')
 for(const label of ['移除镜头','移除音轨','角色版本'])assert.ok(changes.includes(label),`missing ${label}`)
})
