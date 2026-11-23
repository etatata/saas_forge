import { creativeAccessLost, creativeError } from './creative-errors.ts'
import { AuthError } from './auth.ts'
import { recoveryError, type ActionRecovery } from './action-recovery.ts'
import { decodeNarrationLocator, editTimelineSources, narrationLocator, narrationRecoveryMatches, type NarrationRecoveryLocator } from './storyboard-timeline.ts'
import { profileAPI, type ProfileProject } from './profiles.ts'
import { storyboardDocuments, type StoryboardContent, type StoryboardDocument, type StoryboardDocumentWrite, type StoryboardDocumentConfirmation, type NarrationAlignmentCandidate, type NarrationAlignmentInput, type NativeVideoPlanCandidate } from './storyboard-documents.ts'
export function emptyStoryboard():StoryboardContent { return {schemaVersion:1,licenseRegion:'CN',script:'',durationMs:'0',aspectRatio:'9:16',resolution:'720p',shots:[],characters:[],audioTracks:[]} }
type DocumentAPI={project:(signal?:AbortSignal)=>Promise<{revision:string;quoteReview?:ProfileProject["quoteReview"]}>;get:(signal?:AbortSignal)=>Promise<StoryboardDocument>;save:(input:StoryboardDocumentWrite,signal?:AbortSignal)=>Promise<StoryboardDocument>;confirm:(input:StoryboardDocumentConfirmation,signal?:AbortSignal)=>Promise<StoryboardDocument>;
 previewNarration?:(input:NarrationAlignmentInput,signal?:AbortSignal)=>Promise<NarrationAlignmentCandidate>;
 adoptNarration?:(candidate:NarrationAlignmentCandidate,signal?:AbortSignal)=>Promise<StoryboardDocument>;
 version?:(revision:string,signal?:AbortSignal)=>Promise<StoryboardDocument>;
}
type State={quoteReviewError:string;quoteReview:ProfileProject["quoteReview"]|null;loading:boolean;busy:boolean;dirty:boolean;board:StoryboardDocument|null;projectRevision:string;content:StoryboardContent;conflict:StoryboardDocument|null;error:string;notice:string;available:boolean;denied:boolean;stale:boolean;
 narrationCandidate:NarrationAlignmentCandidate|null;narrationPending:NarrationRecoveryLocator|null;narrationError:string;narrationNotice:string;narrationRecoveryUnavailable:boolean;
}
const emptyNarration={narrationCandidate:null,narrationPending:null,narrationError:'',narrationNotice:'',narrationRecoveryUnavailable:false}
export class StoryboardDocumentStore {
 private state:State={quoteReviewError:"",quoteReview:null,loading:true,busy:false,dirty:false,board:null,projectRevision:'0',content:emptyStoryboard(),conflict:null,error:'',notice:'',available:false,denied:false,stale:false,...emptyNarration}
 private listeners=new Set<()=>void>();private controller=new AbortController();private active=true;private generation=0;private reads=0;private reviewReads=0;private api:DocumentAPI
 private narrationRecovery:ActionRecovery|null=null
 private wid:string
 private pid:string
 constructor(wid:string,pid:string,api?:DocumentAPI){
  this.wid=wid;this.pid=pid
  this.api=api??{project:signal=>profileAPI.project(wid,pid,signal??this.controller.signal),get:signal=>storyboardDocuments.get(wid,pid,signal),save:(input,signal)=>storyboardDocuments.save(wid,pid,input,signal),confirm:(input,signal)=>storyboardDocuments.confirm(wid,pid,input,signal),
   previewNarration:(input,signal)=>storyboardDocuments.previewNarration(wid,pid,input,signal),adoptNarration:(candidate,signal)=>storyboardDocuments.adoptNarration(wid,pid,candidate,signal),version:(revision,signal)=>storyboardDocuments.version(wid,pid,revision,signal)}
 }
 configureNarrationRecovery(recovery:ActionRecovery|null){
  try{
   if(!recovery||recovery.workspaceId!==this.wid)throw new Error(recoveryError)
   this.narrationRecovery=recovery
   this.set({narrationPending:decodeNarrationLocator(recovery.read()),narrationRecoveryUnavailable:false,narrationError:''})
  }catch{this.markNarrationRecoveryUnavailable()}
 }
 private markNarrationRecoveryUnavailable(){this.set({narrationError:recoveryError,narrationRecoveryUnavailable:true})}
 snapshot=()=>this.state
 subscribe=(listener:()=>void)=>{this.listeners.add(listener);return()=>{this.listeners.delete(listener)}}
 private set(patch:Partial<State>){if(!this.active)return;this.state={...this.state,...patch};for(const fn of this.listeners)fn()}
 dispose(){this.generation++;this.active=false;this.controller.abort();this.listeners.clear()}
 activate(){this.active=true;this.controller=new AbortController()}
 async load(){
  const request=this.controller;const read=++this.reads;this.reviewReads++
  this.set({loading:true,error:'',quoteReview:null,quoteReviewError:''})
  try{
   const project=await this.api.project(request.signal)
   if(request.signal.aborted||!this.active||read!==this.reads)return
   this.set({projectRevision:project.revision,quoteReview:project.quoteReview??null})
   try{
    const board=await this.api.get(request.signal)
    if(request.signal.aborted||!this.active||read!==this.reads)return
    if(this.state.dirty)this.set({conflict:board.revision!==this.state.board?.revision?board:null})
    else this.set({board,content:structuredClone(board.content),dirty:false,conflict:null,...(this.state.board?.digest!==board.digest||this.state.board?.projectRevision!==board.projectRevision?{narrationCandidate:null}:{})})
    this.set({available:true,denied:false,stale:false})
   }catch(error){
    if(request.signal.aborted||!this.active||read!==this.reads)return
    if(!(error instanceof AuthError)||error.code!=='NOT_FOUND')throw error
    if(this.state.board){this.deny(error);return}
    if(!this.state.dirty)this.set({board:null,content:emptyStoryboard(),dirty:false})
    this.set({available:true,denied:false,stale:false})
   }
  }catch(error){if(!request.signal.aborted&&read===this.reads){if(creativeAccessLost(error))this.deny(error);else this.set({quoteReview:null,stale:this.state.available,error:creativeError(error,'分镜','读取')})}}
  finally{if(!request.signal.aborted&&read===this.reads)this.set({loading:false})}
 }
 edit(content:StoryboardContent){if(!this.state.available||this.state.denied||this.state.loading||this.state.narrationPending||this.state.narrationRecoveryUnavailable&&this.state.content.schemaVersion===2)return;this.set({content:editTimelineSources(this.state.content,content),dirty:true,notice:'',narrationCandidate:null,narrationNotice:''})}
 adoptServer(){const board=this.state.conflict;if(!board||this.state.busy)return;this.set({board,content:structuredClone(board.content),conflict:null,dirty:false,error:'',notice:'已采用服务器版本。',narrationCandidate:null,narrationError:''})}
 rejectAccess(error:unknown,missingIsDenied=true){if(!missingIsDenied&&error instanceof AuthError&&error.code==='NOT_FOUND')return false;if(!creativeAccessLost(error))return false;this.deny(error);return true}
 private deny(error:unknown){
  this.generation++;this.reads++;this.controller.abort();this.controller=new AbortController()
  try{this.narrationRecovery?.clear()}catch{/* The session boundary also clears project locators. */}
  this.set({quoteReviewError:"",quoteReview:null,available:false,denied:true,stale:false,board:null,content:emptyStoryboard(),conflict:null,projectRevision:'0',dirty:false,busy:false,loading:false,notice:'',error:creativeError(error,'分镜','读取'),...emptyNarration})
 }
 private async failure(error:unknown,narrationSource?:StoryboardDocument){if(creativeAccessLost(error)){this.deny(error);return}if(!narrationSource)this.set({error:creativeError(error,'分镜','保存或确认')});if(error instanceof AuthError&&error.code==='CONFLICT'){
  this.reviewReads++;this.set({quoteReview:null,quoteReviewError:''})
  const request=this.controller
  const [board,project]=await Promise.allSettled([this.api.get(request.signal),this.api.project(request.signal)])
  if(request.signal.aborted||!this.active)return
  for(const result of [project,board])if(result.status==='rejected'&&creativeAccessLost(result.reason)&&!(result===board&&result.reason.code==='NOT_FOUND'&&!this.state.board)){this.deny(result.reason);return}
  if(project.status==='fulfilled')this.set({projectRevision:project.value.revision,quoteReview:project.value.quoteReview??null})
  else this.set({quoteReviewError:creativeError(project.reason,'项目报价影响','读取')})
  if(board.status==='fulfilled'){
   const current=board.value
   const sameNarrationSource=narrationSource&&current.id===narrationSource.id&&current.revision===narrationSource.revision&&
    current.digest===narrationSource.digest&&current.projectRevision===narrationSource.projectRevision
   if(sameNarrationSource&&project.status==='fulfilled'&&project.value.revision===narrationSource.projectRevision){
    this.set({narrationError:'请核对旁白文字、分句与当前分镜对白是否逐字一致。'})
   }else if(!sameNarrationSource||project.status==='fulfilled'){
    this.set({conflict:current})
   }
  }
  // A project may advance before its first storyboard exists. Keep local input
  // and the independently refreshed project revision so that saving can recover.
 }}
 async save(){if(this.state.narrationPending||this.state.busy||this.state.loading||this.state.stale||!this.state.available||!this.state.dirty)return;const generation=this.generation;const content=structuredClone(this.state.content);const sent=JSON.stringify(content);this.set({busy:true,error:'',notice:''});try{const board=await this.api.save({expectedRevision:this.state.board?.revision??'0',expectedProjectRevision:this.state.projectRevision,content},this.controller.signal);if(generation!==this.generation)return;this.set({board,dirty:JSON.stringify(this.state.content)!==sent,conflict:null,notice:'已保存新修订；请核对许可后确认。'});await this.refreshProjectReview()}catch(error){if(generation===this.generation)await this.failure(error)}finally{if(generation===this.generation)this.set({busy:false})}}
 async confirm(){const board=this.state.board;if(this.state.narrationPending||this.state.busy||this.state.loading||this.state.stale||!this.state.available||this.state.dirty||!board||board.confirmed)return;const generation=this.generation;this.set({busy:true,error:'',notice:''});try{const current=await this.api.confirm({expectedRevision:board.revision,expectedProjectRevision:board.projectRevision},this.controller.signal);if(generation!==this.generation)return;this.set({board:current,notice:'已确认当前分镜修订。'});await this.refreshProjectReview()}catch(error){if(generation===this.generation)await this.failure(error)}finally{if(generation===this.generation)this.set({busy:false})}}
 adoptNativePlan(candidate:NativeVideoPlanCandidate):boolean {
  const {board,content,projectRevision,dirty,busy,loading,stale,available,narrationPending}=this.state
  if(!board||dirty||busy||loading||stale||!available||narrationPending||content.schemaVersion!==2||candidate.documentDigest!==board.digest||candidate.documentRevision!==board.revision||candidate.projectRevision!==board.projectRevision||candidate.projectRevision!==projectRevision)return false
  this.set({content:{...content,nativeVideoPlan:structuredClone(candidate.plan)},dirty:true,notice:'已将候选加入编辑，请保存新修订后确认。'})
  return true
 }
 discardNarrationCandidate(){if(!this.state.busy&&!this.state.narrationPending)this.set({narrationCandidate:null,narrationError:''})}
 async previewNarration(input:NarrationAlignmentInput){
  const {board,busy,loading,dirty,stale,available,conflict,narrationPending}=this.state
  if(!this.api.previewNarration||!board||busy||loading||dirty||stale||!available||conflict||board.content.schemaVersion!==2)return
  if(input.expectedRevision!==board.revision||input.expectedProjectRevision!==board.projectRevision||input.expectedProjectRevision!==this.state.projectRevision){this.set({narrationError:'分镜与项目修订不同步。请保存当前修订后重试。'});return}
  const generation=this.generation
  this.set({busy:true,narrationError:'',narrationNotice:'',narrationCandidate:null})
  try{
   const candidate=await this.api.previewNarration(input,this.controller.signal)
   if(generation!==this.generation)return
   const current=this.state.board
   if(this.state.dirty||this.state.conflict||!current||candidate.workspaceId!==this.wid||candidate.projectId!==this.pid||candidate.documentId!==current.id||candidate.sourceDigest!==current.digest||candidate.input.expectedRevision!==current.revision||candidate.input.expectedProjectRevision!==current.projectRevision||candidate.input.expectedProjectRevision!==this.state.projectRevision||candidate.input.trackId!==input.trackId){this.set({narrationError:'候选的原分镜来源已经变化，请重新核对。'});return}
   if(narrationPending&&narrationPending.candidateDigest!==candidate.digest){this.set({narrationError:'当前输入与待核对的原候选不一致。请还原原输入或仅核对原结果。'});return}
   this.set({narrationCandidate:candidate})
  }catch(error){
   if(generation!==this.generation||this.rejectAccess(error))return
   this.set({narrationError:creativeError(error,'旁白候选','核对')})
   if(error instanceof AuthError&&error.code==='CONFLICT')await this.failure(error,board)
  }
  finally{if(generation===this.generation)this.set({busy:false})}
 }
 async adoptNarration():Promise<boolean>{
  const {board,narrationCandidate:candidate,narrationPending,busy,dirty,stale,available,narrationRecoveryUnavailable}=this.state
  if(!candidate||!board||!this.api.adoptNarration||busy||dirty||stale||!available||narrationRecoveryUnavailable||this.state.conflict)return false
  const locator=narrationLocator(candidate)
  if(narrationPending&&narrationPending.candidateDigest!==locator.candidateDigest)return false
  if(!narrationPending&&(candidate.documentId!==board.id||candidate.sourceDigest!==board.digest||locator.sourceRevision!==board.revision||locator.projectRevision!==this.state.projectRevision)){this.set({narrationError:'分镜来源已经变化，请重新生成候选。'});return false}
  try{
   if(!this.narrationRecovery)throw new Error(recoveryError)
   this.narrationRecovery.write(locator)
  }catch{this.markNarrationRecoveryUnavailable();return false}
  const generation=this.generation
  this.set({busy:true,narrationPending:locator,narrationError:'',narrationNotice:''})
  try{
   const result=await this.api.adoptNarration(candidate,this.controller.signal)
   if(generation!==this.generation)return false
   if(!this.matchesNarrationResult(result,locator))throw new Error('unexpected narration result')
   return await this.finishNarrationRecovery(locator)
  }catch(error){
   if(generation!==this.generation||this.rejectAccess(error))return false
   if(error instanceof AuthError&&['CONFLICT','INVALID_INPUT','LICENSE_BLOCKED'].includes(error.code)){
    if(!this.clearNarrationRecovery())return false
    this.set({narrationCandidate:null,narrationError:creativeError(error,'旁白候选','采纳')})
    if(error.code==='CONFLICT')await this.failure(error)
   }else this.set({narrationError:'采纳结果待核对。请读取原目标修订，或恢复同一个候选。'})
   return false
  }finally{if(generation===this.generation)this.set({busy:false})}
 }
 async recoverNarration():Promise<boolean>{
  const locator=this.state.narrationPending
  if(!locator||!this.api.version||this.state.busy||!this.state.available||this.state.denied)return false
  const generation=this.generation
  this.set({busy:true,narrationError:'',narrationNotice:''})
  try{
   const result=await this.api.version(locator.targetRevision,this.controller.signal)
   if(generation!==this.generation)return false
   if(this.matchesNarrationResult(result,locator))return await this.finishNarrationRecovery(locator)
   else if(result.workspaceId===this.wid&&result.projectId===this.pid&&result.id===locator.documentId&&result.revision===locator.targetRevision&&this.clearNarrationRecovery()){
    this.set({narrationCandidate:null,narrationError:'原目标修订已被其他编辑占用。已保留输入，请核对当前分镜后重新计算。'})
    await this.failure(new AuthError('CONFLICT'))
   }else if(!this.state.narrationRecoveryUnavailable)this.set({narrationError:'无法核对原目标修订。请保留原操作并重试。'})
  }catch(error){
   if(generation!==this.generation||this.rejectAccess(error,false))return false
   if(error instanceof AuthError&&error.code==='NOT_FOUND'){
    try{await this.api.project(this.controller.signal)}
    catch(accessError){if(generation===this.generation&&!this.rejectAccess(accessError))this.set({narrationError:'无法核对当前项目授权，请重试读取。'});return false}
    if(generation===this.generation)this.set({narrationError:'原目标修订尚未核实。可以重试原候选，或按原文字与时间戳重新核对同一候选。'})
   }else this.set({narrationError:'无法核对原采纳结果，请重试读取。'})
  }finally{if(generation===this.generation)this.set({busy:false})}
  return false
 }
 private matchesNarrationResult(result:StoryboardDocument,locator:NarrationRecoveryLocator){return result.workspaceId===this.wid&&result.projectId===this.pid&&narrationRecoveryMatches(result,locator)}
 private clearNarrationRecovery(){
  try{this.narrationRecovery?.clear();this.set({narrationPending:null});return true}
  catch{this.markNarrationRecoveryUnavailable();return false}
 }
 private async finishNarrationRecovery(locator:NarrationRecoveryLocator){
  if(!this.clearNarrationRecovery())return false
  this.set({narrationCandidate:null,narrationError:'',narrationNotice:`已核对原采纳结果。字幕保存在分镜修订 ${locator.targetRevision}。`})
  await this.load()
  return true
 }
 async refreshProjectReview(){
  if(!this.active||this.state.denied)return
  const request=this.controller;const generation=this.generation;const read=++this.reviewReads
  this.set({quoteReview:null,quoteReviewError:''})
  try{
   const project=await this.api.project(request.signal)
   if(request.signal.aborted||generation!==this.generation||read!==this.reviewReads)return
   this.set({projectRevision:project.revision,quoteReview:project.quoteReview??null})
  }catch(error){
   if(request.signal.aborted||generation!==this.generation||read!==this.reviewReads)return
   if(creativeAccessLost(error))this.deny(error)
   else this.set({quoteReviewError:creativeError(error,'项目报价影响','读取')})
  }
 }

}
