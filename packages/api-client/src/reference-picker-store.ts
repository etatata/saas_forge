import { AuthError, siteJSON } from './auth.ts'
import { listMaterialAssets, uploadMaterialFile, type MaterialUpload } from './materials.ts'
import { profileAPI, type ProfileKind } from './profiles.ts'
import { characterAPI } from './characters.ts'
import type { components } from './schema.d.ts'

export type ReferencePurpose='facts'|'first_frame'|'composition_audio'|'visual_reference'
export type ReferenceKind='file'|ProfileKind|'character'
export type ReferenceCandidate={kind:ReferenceKind;id:string;versionId:string;name:string;revision:string;state:string;mediaKind?:string;upload?:MaterialUpload;preview?:{profileId:string;versionId:string;fileVersionId:string}|{characterId:string;fileVersionId:string}}
type State={items:ReferenceCandidate[];selected:ReferenceCandidate[];kind:ReferenceKind;query:string;nextCursor:string|null;loading:boolean;checking:boolean;uploading:boolean;uploadRetryAvailable:boolean;error:string;notice:string;denied:boolean}
export const referenceKey=(item:ReferenceCandidate)=>`${item.kind}:${item.id}:${item.versionId}`
export const referencePurposeLabel:Record<ReferencePurpose,string>={facts:'创作资料（事实）',first_frame:'视频单首帧',composition_audio:'成片合成音轨',visual_reference:'附件视觉参考（当前不支持）'}
export function referenceBlock(item:ReferenceCandidate,purpose:ReferencePurpose){
 if(item.state!=='ready')return '尚未就绪，不能选用'
 if(purpose==='visual_reference')return '当前文生图不支持附件视觉参考，上传不表示模型已看图'
 if(purpose==='first_frame'&&(item.kind!=='file'||item.mediaKind!=='image'))return '首帧只接受一张精确图片'
 if(purpose==='composition_audio'&&(item.kind!=='file'||item.mediaKind!=='audio'))return '合成音轨只接受音频'
 if(purpose==='facts'&&item.kind==='file')return '请选商品、门店、品牌或角色的事实资料'
 return ''
}
export class ReferencePickerStore{
 private listeners=new Set<()=>void>();private request?:AbortController;private generation=0;private active=true;private uploadIntent?:{file:File;key:string};private uploadRequest?:AbortController
 private state:State
 private workspaceId:string
 readonly purpose:ReferencePurpose
 constructor(workspaceId:string,purpose:ReferencePurpose,initial:ReferenceCandidate[]=[]){this.workspaceId=workspaceId;this.purpose=purpose;this.state={items:[],selected:initial.map(i=>({...i})),kind:purpose==='facts'?'product':'file',query:'',nextCursor:null,loading:true,checking:false,uploading:false,uploadRetryAvailable:false,error:'',notice:'',denied:false}}
 activate(initial:ReferenceCandidate[]=[]){if(!this.active){this.active=true;this.state={...this.state,selected:initial.map(i=>({...i})),denied:false,error:"",loading:true}}}
 snapshot=()=>this.state
 subscribe=(fn:()=>void)=>{this.listeners.add(fn);return()=>{this.listeners.delete(fn)}}
 private update(p:Partial<State>){if(!this.active)return;this.state={...this.state,...p};this.listeners.forEach(fn=>fn())}
 private fail(error:unknown){if(error instanceof AuthError&&['UNAUTHENTICATED','FORBIDDEN','NOT_FOUND'].includes(error.code)){this.generation++;this.request?.abort();this.uploadRequest?.abort();this.uploadIntent=undefined;this.update({items:[],selected:[],query:'',nextCursor:null,denied:true,uploadRetryAvailable:false,error:'访问权限已变化，请关闭并返回工作空间。',loading:false,checking:false,uploading:false})}else this.update({error:error instanceof AuthError?error.message:'读取或核对失败，已保留搜索与候选，请重试。'})}
 search(kind:ReferenceKind,query:string){if(!this.active||this.state.denied||this.state.checking||this.state.uploading)return;this.request?.abort();this.generation++;this.update({kind,query,items:[],nextCursor:null,loading:true,error:''})}
 async load(kind:ReferenceKind=this.state.kind,query=this.state.query,more=false){
  if(!this.active||this.state.denied||this.state.checking)return
  this.request?.abort();const request=new AbortController();this.request=request;const generation=++this.generation;const cursor=more?this.state.nextCursor??'':''
  this.update({kind,query,loading:true,error:'',...(more?{}:{items:[],nextCursor:null})})
  try{
   let items:ReferenceCandidate[],nextCursor:string|null
   if(kind==='file'){
    const page=await listMaterialAssets(this.workspaceId,{q:query,cursor,kind:this.purpose==='first_frame'?'image':this.purpose==='composition_audio'?'audio':''},request.signal)
    items=page.items.filter(i=>i.workspaceId===this.workspaceId).map(i=>({kind:'file',id:i.id,versionId:i.versionId,name:i.name,revision:i.organizationRevision,state:i.state,mediaKind:i.media?.kind,upload:i}));nextCursor=page.nextCursor
   }else if(kind==='character'){
    const page=await characterAPI.list(this.workspaceId,query,cursor,request.signal)
    items=page.items.map(i=>({kind:'character',id:i.id,versionId:i.currentVersion.id,name:i.currentVersion.name,revision:i.currentVersion.revision,state:'ready',preview:{characterId:i.id,fileVersionId:i.currentVersion.imageFileVersionId}}));nextCursor=page.nextCursor
   }else{
    const page=await profileAPI.list(this.workspaceId,kind,query,cursor,request.signal)
    items=page.items.filter(i=>i.workspaceId===this.workspaceId).map(i=>({kind:i.kind,id:i.id,versionId:i.currentVersion?.id??'',name:typeof i.currentVersion?.data.name==='string'?i.currentVersion.data.name:i.name,revision:i.currentVersion?.revision??i.revision,state:i.currentVersion?.schemaVersion===2?'ready':'unavailable',preview:i.currentVersion?.files[0]?{profileId:i.id,versionId:i.currentVersion.id,fileVersionId:i.currentVersion.files[0].fileVersionId}:undefined}));nextCursor=page.nextCursor
   }
   if(!request.signal.aborted&&generation===this.generation)this.update({items:more?[...this.state.items,...items]:items,nextCursor})
  }catch(error){if(!request.signal.aborted&&generation===this.generation)this.fail(error)}finally{if(generation===this.generation)this.update({loading:false})}
 }
 toggle(item:ReferenceCandidate){
  if(this.state.checking||this.state.uploading||this.state.loading||this.state.denied||referenceBlock(item,this.purpose))return
  const key=referenceKey(item),existing=this.state.selected.some(i=>referenceKey(i)===key)
  if(existing){this.remove(key);return}
  if(this.state.selected.some(i=>i.kind===item.kind&&i.id===item.id))return this.update({error:'已选此资料的另一精确版本，请先移除原候选，再明确选择新版。'})
  if((this.purpose==='first_frame'||this.purpose==='composition_audio')&&this.state.selected.length)return this.update({error:'此入口仅选择一项；请先移除原候选，再明确另选。'})
  if(this.state.selected.length>=32)return this.update({error:'候选数量已达上限，请先移除不需要的项。'})
  this.update({selected:[...this.state.selected,{...item}],error:''})
 }
 remove(key:string){if(!this.state.checking&&!this.state.denied)this.update({selected:this.state.selected.filter(i=>referenceKey(i)!==key),error:''})}
 async confirm(region:string):Promise<ReferenceCandidate[]|null>{
  if(!this.active||this.state.denied||this.state.checking||this.state.loading||this.state.uploading||this.state.error||(!this.state.selected.length&&this.purpose!=='facts'))return null
  const selected=this.state.selected.map(i=>({...i}));if(selected.some(i=>referenceBlock(i,this.purpose)))return null
  this.request?.abort();const request=new AbortController();this.request=request;const generation=++this.generation;this.update({checking:true,error:''})
  try{
   for(const item of selected){
    const params=new URLSearchParams({kind:item.kind,id:item.id,versionId:item.versionId,purpose:this.purpose,region})
    const view=await siteJSON('merchant',`/api/v1/workspaces/${encodeURIComponent(this.workspaceId)}/reference-selection-check?${params}`,'GET',undefined,{},request.signal) as components['schemas']['ReferenceSelectionCheck']
    if(!this.active||request.signal.aborted||generation!==this.generation)return null
    if(view.kind!==item.kind||view.id!==item.id||view.versionId!==item.versionId||view.purpose!==this.purpose||view.region!==region)throw new Error('source mismatch')
    if(!view.available){this.update({error:`${item.name}：${view.reason||'当前用途不可用，请显式另选。'}`});return null}
   }
   return selected
  }catch(error){if(!request.signal.aborted&&generation===this.generation)this.fail(error);return null}finally{if(generation===this.generation)this.update({checking:false})}
 }
 async upload(file:File){
  if(!this.active||this.state.denied||this.state.uploading||this.state.checking)return
  if(!this.uploadIntent||this.uploadIntent.file!==file)this.uploadIntent={file,key:crypto.randomUUID()}
  const intent=this.uploadIntent;const request=new AbortController();this.uploadRequest=request;this.update({uploading:true,error:'',notice:'正在上传并验证；不会自动选入候选。'})
  try{await uploadMaterialFile(this.workspaceId,file,intent.key,request.signal);if(!this.active||request.signal.aborted)return;this.uploadIntent=undefined;this.update({uploadRetryAvailable:false,notice:'上传并验证完成。请按明确用途另行选取，不表示已获制作许可。'});await this.load('file',this.state.query)}catch(error){if(!request.signal.aborted){this.fail(error);if(!this.state.denied)this.update({uploadRetryAvailable:true,notice:'上传尚未完成；可按原意图重试，不会自动选入。'})}}finally{this.update({uploading:false})}
 }
 async retryUpload(){if(this.uploadIntent)await this.upload(this.uploadIntent.file)}
 dispose(){this.active=false;this.generation++;this.request?.abort();this.uploadRequest?.abort();this.uploadIntent=undefined;this.state={...this.state,items:[],selected:[],query:'',loading:false,checking:false,uploading:false,uploadRetryAvailable:false};this.listeners.clear()}
}
