import { creativeAccessLost, creativeError } from './creative-errors.ts'
import { storyboardDocuments } from './storyboard-documents.ts'
import type { components } from './schema.d.ts'
type Requirement=components['schemas']['LicenseRequirement']
type Status=components['schemas']['ProjectLicenses']
type API={get:(signal?:AbortSignal)=>Promise<Status>;remove:(input:Requirement,signal?:AbortSignal)=>Promise<Status>}
type State={loading:boolean;busy:boolean;available:boolean;status:Status|null;review:Requirement|null;acknowledged:boolean;error:string;notice:string;denied:boolean}
const key=(r:Requirement)=>[r.subjectType,r.subjectId,r.purpose,r.region].join(':')
export const manuallyRemovable=(r:Requirement)=>r.sources?.some(source=>source==='legacy'||source==='manual')??false
export class ProjectLicenseReviewStore {
 private state:State={loading:true,busy:false,available:false,status:null,review:null,acknowledged:false,error:'',notice:'',denied:false}
 private listeners=new Set<()=>void>();private controller=new AbortController();private active=true;private api:API;private onAccessLost?:(error:unknown)=>boolean
 constructor(wid:string,pid:string,api?:API,onAccessLost?:(error:unknown)=>boolean){this.onAccessLost=onAccessLost;this.api=api??{get:signal=>storyboardDocuments.licenses(wid,pid,signal),remove:(input,signal)=>storyboardDocuments.removeRequirement(wid,pid,input,signal)}}
 snapshot=()=>this.state
 subscribe=(listener:()=>void)=>{this.listeners.add(listener);return()=>{this.listeners.delete(listener)}}
 private set(patch:Partial<State>){if(!this.active)return;this.state={...this.state,...patch};for(const listener of this.listeners)listener()}
 activate(){this.active=true;this.controller=new AbortController()}
 dispose(){this.active=false;this.controller.abort();this.listeners.clear()}
 async load(){
  if(this.state.busy)return
  const request=this.controller;this.set({loading:true,available:false,error:''})
  try{const status=await this.api.get(request.signal);if(!request.signal.aborted)this.set({status,available:true,denied:false,review:null,acknowledged:false})}
  catch(error){if(!request.signal.aborted){this.onAccessLost?.(error);this.set({error:creativeError(error,'项目许可','读取'),...(creativeAccessLost(error)?{status:null,review:null,acknowledged:false,denied:true}: {})})}}
  finally{if(!request.signal.aborted)this.set({loading:false})}
 }
 review(input:Requirement){
  if(!this.state.available||this.state.busy)return
  const actual=this.state.status?.requirements.find(r=>key(r)===key(input))
  if(!actual||!manuallyRemovable(actual))return
  this.set({review:structuredClone(actual),acknowledged:false,error:'',notice:''})
 }
 cancelReview(){if(!this.state.busy)this.set({review:null,acknowledged:false})}
 acknowledge(value:boolean){if(this.state.review&&this.state.available&&!this.state.busy)this.set({acknowledged:value})}
 async remove(){
  const review=this.state.review
  if(!this.state.available||this.state.busy||!this.state.acknowledged||!review)return
  const request=this.controller;this.set({busy:true,error:'',notice:''})
  try{
   const {subjectType,subjectId,purpose,region}=review
   const status=await this.api.remove({subjectType,subjectId,purpose,region},request.signal)
   if(!request.signal.aborted)this.set({status,review:null,acknowledged:false,notice:'已移除手工或历史来源；仍有效的要求见当前列表，请重新核对许可。'})
  }catch(error){if(!request.signal.aborted){this.onAccessLost?.(error);this.set({available:false,acknowledged:false,error:`${creativeError(error,'项目许可','移除')} 请先刷新项目许可，再核对当前来源。`,...(creativeAccessLost(error)?{status:null,review:null,denied:true}: {})})}}
  finally{if(!request.signal.aborted)this.set({busy:false})}
 }
}
