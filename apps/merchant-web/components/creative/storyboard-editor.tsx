"use client"

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react"
import { Plus, Save, Send, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { browserActionRecovery, clearProjectActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { useMerchantSessionScope } from "../auth/merchant-session-context"
import { creativeError } from "../../../../packages/api-client/src/creative-errors"
import { StoryboardDocumentStore } from "../../../../packages/api-client/src/storyboard-document-store"
import { storyboardDocuments, type StoryboardContent, type StoryboardShot, type StoryboardProfileReference } from "../../../../packages/api-client/src/storyboard-documents"
import { characterAPI, type Character } from "../../../../packages/api-client/src/characters"
import { listMaterialAssets, type MaterialUpload } from "../../../../packages/api-client/src/materials"
import type { components } from "../../../../packages/api-client/src/schema"

import { ReferencePicker } from "./reference-picker"
import type { ReferenceCandidate } from "../../../../packages/api-client/src/reference-picker-store"
import { ProjectQuoteReview } from "./project-quote-review"
import { MarketingStagePreviewPanel } from "./marketing-stage-preview"
import { TaskWaitRecovery } from "./task-wait-recovery"
import { TaskInputSupplements } from "./task-input-supplements"
import { StoryboardBudget } from "./storyboard-budget"
import { MarketingTaskStatusPanel } from "./marketing-task-status"
import { storyboardCharacterChoices } from "./storyboard-revisions"
import { StoryboardRevisionImpact } from "./storyboard-revision-impact"
import { ProjectLicenseRequirements } from "./project-license-requirements"
import { StoryboardAudioTracks } from "./storyboard-audio"
import { StoryboardNarration } from "./storyboard-narration"
import { enableTimeline } from "../../../../packages/api-client/src/storyboard-timeline"

const field="grid gap-2 text-sm"
const select="h-9 rounded-lg border bg-background px-3 text-sm"
type StoryboardEditorProps = {workspaceId:string;projectId:string;videoTaskId?:string}
export function StoryboardEditor(props:StoryboardEditorProps){return <DocumentEditor key={`${props.workspaceId}:${props.projectId}:${props.videoTaskId??""}`} {...props}/>}
function DocumentEditor({workspaceId,projectId,videoTaskId}:StoryboardEditorProps){
 const scope=useMerchantSessionScope()
 const [store]=useState(()=>new StoryboardDocumentStore(workspaceId,projectId))
 const state=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot)
 const detailGeneration=useRef({value:0,historyRequest:null as AbortController|null})
 const onAdoptNativePlan=useCallback((candidate:Parameters<StoryboardDocumentStore['adoptNativePlan']>[0])=>store.adoptNativePlan(candidate),[store])
 const refreshQuoteReview=useCallback(()=>{void store.refreshProjectReview()},[store])
 const [selection,setSelection]=useState<{task:string;showPreview:boolean}|null>(null)
 const [recoveryTarget,setRecoveryTarget]=useState<{taskId:string;scope:string}|null>(null)
 const [readyPreview,setReadyPreview]=useState<{scope:string;task:string}|null>(null)
 const [previewRefresh,setPreviewRefresh]=useState(0)
 const selectedTask=selection?.task??videoTaskId
 const previewTask=selection?.showPreview===false?undefined:selectedTask
 const onPreviewTaskChange=useCallback((task:string,showPreview:boolean)=>{
  setSelection(previous=>previous?.task===task&&previous.showPreview===showPreview?previous:{task,showPreview})
  setReadyPreview(previous=>previous?.task===task?previous:null)
 },[])
 const onStageReadiness=useCallback((task:string,ready:boolean)=>{
  setReadyPreview(previous=>ready?{scope,task}:previous?.task===task?null:previous)
  if(ready&&!store.snapshot().board)void store.load()
 },[scope,store])
 const onPreviewStale=useCallback((task:string)=>{
  onStageReadiness(task,false)
  if(task===previewTask)setPreviewRefresh(value=>value+1)
 },[onStageReadiness,previewTask])
 const onAccessLost=useCallback((error:unknown)=>store.rejectAccess(error),[store])
 const onHistoryAccessLost=useCallback((error:unknown)=>store.rejectAccess(error,false),[store])
 const [characters,setCharacters]=useState<Character[]>([]);const [files,setFiles]=useState<MaterialUpload[]>([]);const [resourceError,setResourceError]=useState("")
 const [check,setCheck]=useState<components["schemas"]["ProjectLicenseCheck"]|null>(null);const [licenseBusy,setLicenseBusy]=useState(false);const [licenseError,setLicenseError]=useState("");const [historyRevision,setHistoryRevision]=useState("");const [history,setHistory]=useState<string|null>(null);const [historyError,setHistoryError]=useState("");const [historyBusy,setHistoryBusy]=useState(false)
 useEffect(()=>{const generation=detailGeneration.current;store.activate();const controller=new AbortController();try{store.configureNarrationRecovery(browserActionRecovery(scope,['storyboard-narration',projectId]))}catch{store.configureNarrationRecovery(null)}void store.load().then(()=>{if(!controller.signal.aborted)void store.recoverNarration()});void Promise.all([characterAPI.list(workspaceId,"","",controller.signal),listMaterialAssets(workspaceId,{},controller.signal)]).then(([page,assets])=>{if(!controller.signal.aborted&&!store.snapshot().denied){setCharacters(page.items);setFiles(assets.items.filter(file=>file.state==="ready"))}}).catch(()=>{if(!controller.signal.aborted)setResourceError("角色或素材列表暂不可用；已保存的精确引用仍保留，请从角色或素材页维护后重试。")});return()=>{generation.value++;generation.historyRequest?.abort();controller.abort();store.dispose()}},[store,workspaceId,scope,projectId])
 useEffect(()=>{const warn=(e:BeforeUnloadEvent)=>{if(state.dirty){e.preventDefault();e.returnValue=""}};window.addEventListener("beforeunload",warn);return()=>window.removeEventListener("beforeunload",warn)},[state.dirty])
 const [comparedRevision,setComparedRevision]=useState("")
 const [adoptionRevision,setAdoptionRevision]=useState<string|null>(null)
 useEffect(()=>store.subscribe(()=>{if(store.snapshot().denied){try{clearProjectActionRecovery(window.sessionStorage,scope,projectId)}catch{/* Storage remains closed to subsequent actions. */}detailGeneration.current.value++;detailGeneration.current.historyRequest?.abort();setHistoryError("");setHistoryBusy(false);setCharacters([]);setFiles([]);setCheck(null);setLicenseBusy(false);setHistory(null);setHistoryRevision("");setLicenseError("");setResourceError("");setComparedRevision("");setAdoptionRevision(null)}}),[store,scope,projectId])
 const c=state.content;const edit=store.edit.bind(store);const disabled=state.busy||state.loading||state.stale||!state.available
 const editDisabled=disabled||!!state.narrationPending||(c.schemaVersion===2&&state.narrationRecoveryUnavailable)
 const timelineReady=c.schemaVersion!==2||!!c.nativeVideoPlan
 function adoptRegeneratedPreview({content,targetShotId}:{content:StoryboardContent;targetShotId?:string}){
  if(editDisabled||state.dirty)return
  if(targetShotId){
   const generated=content.shots.find(item=>item.id===targetShotId)
   if(!generated||!c.shots.some(item=>item.id===targetShotId)){
    setResourceError("当前分镜已没有这个镜头，请先核对已保存修订。")
    return
   }
   edit({...c,shots:c.shots.map(item=>item.id===targetShotId?{...item,keyframeVersionId:generated.keyframeVersionId}:item)})
  }else{
   edit({...content,characters:c.characters,audioTracks:c.audioTracks})
  }
  setResourceError("")
  setCheck(null)
 }
 function openTimeline(profile:StoryboardProfileReference){
  const next=enableTimeline(c,profile,files)
  if(!next){setResourceError('请先在素材页核对每条音轨的原精确版本，并重新读取分镜。');return}
  if(state.narrationRecoveryUnavailable){setResourceError('无法保存旁白恢复定位，请恢复浏览器存储后刷新。');return}
  setResourceError('');edit(next)
 }
 const shot=(index:number,patch:Partial<StoryboardShot>)=>edit({...c,shots:c.shots.map((s,i)=>i===index?{...s,...patch}:s)})
 const characterChoices=storyboardCharacterChoices(characters,c.characters)
 const resourceNames=Object.fromEntries([...files.map(item=>[`file:${item.versionId}`,item.name]),...characters.flatMap(item=>[[`character:${item.id}`,item.name],[`voice:${item.id}`,item.name]])])
 const fileCandidate=(version:string|null):ReferenceCandidate[]=>{const item=files.find(f=>f.versionId===version);return item?[{kind:"file",id:item.id,versionId:item.versionId,name:item.name,revision:item.organizationRevision,state:item.state,mediaKind:item.media?.kind,upload:item}]:[]}
 const characterCandidates:ReferenceCandidate[]=c.characters.map(ref=>({kind:"character",id:ref.id,versionId:ref.versionId,name:characterChoices.find(item=>item.id===ref.id)?.label??"已保存角色",revision:"已保存",state:"ready"}))

 const name=(id:string)=>characterChoices.find(item=>item.id===id)?.label??"已保存角色"
 const comparisonPending=!!state.board&&state.board.revision!=="1"&&comparedRevision!==state.board.revision
 async function licenses(confirm:boolean){
  if(!state.board||state.dirty||disabled)return
  const generation=detailGeneration.current.value;setLicenseBusy(true);setLicenseError("")
  try{const value=confirm&&check?await storyboardDocuments.confirmLicenses(workspaceId,projectId,check.id,state.board.projectRevision):await storyboardDocuments.checkLicenses(workspaceId,projectId,state.board.projectRevision)
   if(generation===detailGeneration.current.value&&!store.snapshot().denied)setCheck(value)
  }catch(error){if(generation===detailGeneration.current.value&&!store.rejectAccess(error))setLicenseError(creativeError(error,'分镜许可','核对'))}
  finally{if(generation===detailGeneration.current.value)setLicenseBusy(false)}
 }
 async function readHistory(){
  if(disabled||historyBusy||!historyRevision)return
  const boundary=detailGeneration.current;boundary.historyRequest?.abort()
  const request=new AbortController();boundary.historyRequest=request
  const generation=boundary.value;setHistory(null);setHistoryError("");setHistoryBusy(true)
  try{const old=await storyboardDocuments.version(workspaceId,projectId,historyRevision,request.signal);if(!request.signal.aborted&&generation===boundary.value&&!store.snapshot().denied)setHistory(JSON.stringify(old.content,null,2))}
  catch(error){if(!request.signal.aborted&&generation===boundary.value&&!store.rejectAccess(error,false))setHistoryError(error instanceof AuthError&&error.code==="NOT_FOUND"?"历史分镜修订不存在或当前不可访问，请核对修订号后重试。当前分镜输入仍保留。":creativeError(error,'历史分镜','读取'))}
  finally{if(!request.signal.aborted&&generation===boundary.value)setHistoryBusy(false)}
 }
 function addShot(){const start=c.shots.at(-1)?.endMs??"0";const end=String(Number(start)+3000);edit({...c,durationMs:end,shots:[...c.shots,{id:crypto.randomUUID(),title:`镜头 ${c.shots.length+1}`,startMs:start,endMs:end,dialogue:"",characterIds:[],keyframeVersionId:null,voiceCharacterId:null}]})}
 return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]"><MerchantSidebar workspaceId={workspaceId} section="projects"/><main className="min-w-0 space-y-6 p-6 lg:p-10">
 <header className="flex flex-wrap items-start justify-between gap-4"><div><a className="text-sm text-primary underline" href={`/w/${workspaceId}/projects`} onClick={event=>{if(state.dirty&&!window.confirm("还有未保存修改，确认离开？"))event.preventDefault()}}>返回项目</a><h1 className="mt-3 text-3xl font-semibold tracking-tight">脚本与分镜</h1><p className="mt-2 text-sm text-muted-foreground">项目共享 · 分镜修订 {state.board?.revision??"0"} · 项目修订 {state.projectRevision} · {state.dirty?"有未保存修改":state.board?.confirmed?"已确认":"待确认"}</p></div><div className="flex gap-2"><Button variant="outline" disabled={editDisabled||!state.dirty} onClick={()=>void store.save()}><Save/>保存新修订</Button><Button disabled={editDisabled||state.dirty||!state.board||state.board.confirmed||comparisonPending||!timelineReady} onClick={()=>void store.confirm()}><Send/>确认当前分镜</Button></div></header>
 {state.error&&<div role="alert" className="rounded-xl border border-destructive/40 p-4 text-sm text-destructive">{state.error}<p className="mt-2">{state.denied?"受影响的私有分镜与操作上下文已清理。":state.dirty?"本地修改已保留。":"请重新读取并核对。"}{state.stale&&" 未刷新：当前显示上次读取的内容，确认与制作已暂停。"}<Button variant="outline" disabled={state.loading||state.busy} onClick={()=>void store.load()}>重试读取</Button></p></div>}{state.denied&&<a className="text-sm text-primary underline" href="/login">重新登录</a>}{state.notice&&<p role="status" className="rounded-xl bg-muted p-4 text-sm">{state.notice}</p>}
 {state.conflict&&<section className="rounded-xl border p-4"><h2 className="font-semibold">比较服务器版本（修订 {state.conflict.revision}）</h2><p className="my-2 text-sm text-muted-foreground">左侧为本地修改，右侧为服务器版本。采用服务器版本会放弃本地修改。</p><div className="grid gap-3 md:grid-cols-2"><pre className="max-h-60 overflow-auto whitespace-pre-wrap rounded-lg bg-muted p-3 text-xs">{JSON.stringify(c,null,2)}</pre><pre className="max-h-60 overflow-auto whitespace-pre-wrap rounded-lg bg-muted p-3 text-xs">{JSON.stringify(state.conflict.content,null,2)}</pre></div><Button className="mt-3" variant="outline" disabled={state.busy} onClick={()=>setAdoptionRevision(state.conflict!.revision)}>采用服务器版本</Button>{adoptionRevision===state.conflict.revision&&<div role="group" aria-label="确认采用服务器版本" className="mt-3 space-y-3 rounded-lg border p-3"><p className="text-sm">确认放弃当前本地修改并采用服务器修订 {adoptionRevision}？</p><div className="flex flex-wrap gap-3"><Button variant="outline" disabled={state.busy} onClick={()=>setAdoptionRevision(null)}>继续保留本地修改</Button><Button disabled={state.busy} onClick={()=>{if(store.snapshot().conflict?.revision===adoptionRevision){store.adoptServer();setAdoptionRevision(null)}}}>确认放弃本地修改并采用</Button></div></div>}</section>}
 {scope&&selectedTask&&state.available&&<MarketingTaskStatusPanel key={`${scope}:${selectedTask}`} workspaceId={workspaceId} projectId={projectId} taskId={selectedTask} onOpenRecovery={taskId=>setRecoveryTarget({taskId,scope})}/>}
 {scope&&previewTask&&state.available&&<MarketingStagePreviewPanel key={`${scope}:${previewTask}:${previewRefresh}`} workspaceId={workspaceId} projectId={projectId} taskId={previewTask} sessionScope={scope} onReadiness={onStageReadiness} onAdopt={editDisabled||state.dirty?undefined:adoptRegeneratedPreview}/>}
 {state.loading?<p role="status">正在读取分镜…</p>:state.available&&<>
 <ProjectQuoteReview review={state.quoteReview}/>
 {scope&&<TaskInputSupplements key={scope} workspaceId={workspaceId} projectId={projectId} disabled={disabled} onAccessLost={onAccessLost}/>}
 <TaskWaitRecovery key={scope} workspaceId={workspaceId} projectId={projectId} sessionScope={scope} disabled={disabled||state.dirty} selected={recoveryTarget&&recoveryTarget.scope===scope&&recoveryTarget.taskId===selectedTask?recoveryTarget:undefined}/>
 {state.quoteReviewError&&<div role="alert" className="rounded-lg border p-3 text-sm"><p>{state.quoteReviewError}</p><Button variant="outline" onClick={refreshQuoteReview}>重试读取报价影响</Button></div>}
 {state.board&&<StoryboardRevisionImpact workspaceId={workspaceId} projectId={projectId} board={state.board} content={c} dirty={state.dirty} onCompared={setComparedRevision} onAccessLost={onHistoryAccessLost}/>}
 <fieldset disabled={editDisabled} className="space-y-6"><section className="rounded-2xl border p-5"><h2 className="mb-4 font-semibold">脚本与规格</h2><label className={field}>脚本<textarea aria-label="脚本" value={c.script} onChange={e=>edit({...c,script:e.target.value})} className="min-h-32 rounded-lg border bg-background p-3" maxLength={16000}/></label><div className="mt-4 grid gap-4 sm:grid-cols-4"><label className={field}>总时长（毫秒）<Input value={c.durationMs} onValueChange={v=>edit({...c,durationMs:v})} inputMode="numeric"/></label><label className={field}>比例<select className={select} value={c.aspectRatio} onChange={e=>edit({...c,aspectRatio:e.target.value as typeof c.aspectRatio})}>{["9:16","16:9","1:1"].map(v=><option key={v}>{v}</option>)}</select></label><label className={field}>分辨率<select className={select} value={c.resolution} onChange={e=>edit({...c,resolution:e.target.value as typeof c.resolution})}>{["720p","1080p"].map(v=><option key={v}>{v}</option>)}</select></label><label className={field}>推广许可地域<Input value={c.licenseRegion} maxLength={2} onValueChange={v=>edit({...c,licenseRegion:v.toUpperCase()})}/></label></div><p className="mt-3 text-xs text-muted-foreground">镜头按顺序连续覆盖总时长；最终制作规格还需通过能力档位检查。</p></section>
 <section className="rounded-2xl border p-5"><div className="flex items-center justify-between"><h2 className="font-semibold">镜头结构</h2><Button size="sm" variant="outline" onClick={addShot}><Plus/>添加镜头</Button></div>{!c.shots.length&&<p className="mt-4 text-sm text-muted-foreground">暂无镜头。添加第一个镜头后编辑脚本与时段。</p>}<div className="mt-4 space-y-4">{c.shots.map((s,index)=><article key={s.id} className="rounded-xl border bg-muted/15 p-4"><div className="grid gap-3 sm:grid-cols-[1fr_140px_140px_40px]"><label className={field}>镜头 {index+1} 标题<Input value={s.title} onValueChange={v=>shot(index,{title:v})}/></label><label className={field}>开始（毫秒）<Input value={s.startMs} onValueChange={v=>shot(index,{startMs:v})}/></label><label className={field}>结束（毫秒）<Input value={s.endMs} onValueChange={v=>shot(index,{endMs:v})}/></label><Button variant="ghost" size="icon" aria-label={`删除镜头 ${index+1}`} onClick={()=>edit({...c,shots:c.shots.filter(item=>item.id!==s.id)})}><Trash2/></Button></div><label className={`${field} mt-4`}>对白 / 旁白<textarea value={s.dialogue} onChange={e=>shot(index,{dialogue:e.target.value})} className="min-h-20 rounded-lg border bg-background p-3"/></label><div className="mt-4 grid gap-3 md:grid-cols-2"><div className={field}><span>视频单首帧</span><p className="break-all text-xs text-muted-foreground">{s.keyframeVersionId?`${files.find(f=>f.versionId===s.keyframeVersionId)?.name??"已保存首帧（名称待核对）"} · ${s.keyframeVersionId}`:"未选择首帧"}</p><div className="flex flex-wrap gap-2"><ReferencePicker workspaceId={workspaceId} purpose="first_frame" label={`选择镜头 ${index+1} 视频首帧`} allowedKinds={["file"]} region={c.licenseRegion} initial={fileCandidate(s.keyframeVersionId)} onApply={items=>shot(index,{keyframeVersionId:items[0].versionId})}/>{s.keyframeVersionId&&<Button type="button" variant="ghost" onClick={()=>shot(index,{keyframeVersionId:null})}>解除首帧候选</Button>}</div></div><label className={field}>配音角色<select className={select} value={s.voiceCharacterId??""} onChange={e=>shot(index,{voiceCharacterId:e.target.value||null})}><option value="">不使用角色声音</option>{s.characterIds.map(id=><option key={id} value={id}>{name(id)}</option>)}</select></label></div><div className="mt-3 flex flex-wrap gap-4">{c.characters.map(r=><label key={r.id} className="flex items-center gap-2 text-sm"><input type="checkbox" checked={s.characterIds.includes(r.id)} onChange={e=>shot(index,{characterIds:e.target.checked?[...s.characterIds,r.id]:s.characterIds.filter(id=>id!==r.id),voiceCharacterId:!e.target.checked&&s.voiceCharacterId===r.id?null:s.voiceCharacterId})}/>{name(r.id)}</label>)}</div></article>)}</div></section>
 <section className="rounded-2xl border p-5"><h2 className="mb-3 font-semibold">项目角色</h2>{resourceError&&<p role="alert" className="mb-3 text-sm text-destructive">{resourceError}</p>}<ReferencePicker workspaceId={workspaceId} purpose="facts" label="选择角色精确版本" allowedKinds={["character"]} region={c.licenseRegion} initial={characterCandidates} onApply={items=>{if(c.characters.some(ref=>!items.some(item=>item.id===ref.id)&&c.shots.some(shot=>shot.characterIds.includes(ref.id)))){setLicenseError("请先从镜头移除该角色，再解除项目角色候选。");return}edit({...c,characters:items.map(item=>({id:item.id,versionId:item.versionId}))})}}/><div className="mt-3 space-y-2">{c.characters.map(ref=><p key={ref.id} className="break-all text-sm">{name(ref.id)} · 精确版本 {ref.versionId} · 角色事实/许可候选</p>)}</div><p className="mt-3 text-xs text-muted-foreground">角色更新不自动替换已保存版本；选择不表示模型读取形象图片，声音仍须原许可检查。</p></section>
 <StoryboardAudioTracks key={scope??"unavailable"} workspaceId={workspaceId} projectId={projectId} savedRevision={scope&&state.available&&!state.dirty&&!state.stale?state.board?.revision:undefined} content={c} files={files} onEdit={edit} onAccessLost={onHistoryAccessLost}/></fieldset>
 <StoryboardNarration store={store} state={state} files={files} disabled={disabled}/>

 <section className="rounded-2xl border p-5"><h2 className="font-semibold">许可与确认</h2><p className="my-3 text-sm text-muted-foreground">先保存分镜；角色与文件依赖将登记到项目。运行并确认许可检查后，再确认当前分镜。</p>{licenseError&&<p role="alert" className="mb-3 text-sm text-destructive">{licenseError}</p>}<div className="flex flex-wrap gap-3"><Button variant="outline" disabled={disabled||licenseBusy||state.dirty||!state.board} onClick={()=>void licenses(false)}>运行许可检查</Button><Button variant="outline" disabled={disabled||licenseBusy||state.dirty||!check?.passed||!!check.confirmedAt} onClick={()=>void licenses(true)}>确认许可检查</Button><a className="self-center text-sm text-primary underline" href={`/w/${workspaceId}/assets/characters`}>维护角色许可</a></div>{check&&<p role="status" className="mt-3 text-sm">许可检查：{check.passed?check.confirmedAt?"已确认":"通过，待确认":"未通过，请处理依赖许可"} · 项目修订 {check.projectRevision}</p>}<ProjectLicenseRequirements key={state.board?.revision??"0"} workspaceId={workspaceId} projectId={projectId} resourceNames={resourceNames} onChanged={()=>setCheck(null)} onAccessLost={onAccessLost}/></section>
 {state.board&&<StoryboardBudget key={`${state.board.id}:${state.board.revision}`} workspaceId={workspaceId} projectId={projectId} board={state.board} selectedTaskId={selectedTask} readyPreviewTask={readyPreview?.scope===scope?readyPreview.task:""} onPreviewTaskChange={onPreviewTaskChange} onPreviewStale={onPreviewStale} dirty={state.dirty||state.stale} disabled={editDisabled} onEnableTimeline={openTimeline} onAdoptPlan={onAdoptNativePlan} onAccessLost={onAccessLost} onQuoteChanged={refreshQuoteReview}/>}
 <section className="rounded-2xl border p-5"><h2 className="font-semibold">历史修订</h2><div className="mt-3 flex gap-3"><Input aria-label="历史修订号" value={historyRevision} onValueChange={value=>{detailGeneration.current.historyRequest?.abort();setHistoryRevision(value);setHistory(null);setHistoryError("");setHistoryBusy(false)}} className="max-w-40"/><Button variant="outline" disabled={!historyRevision||historyBusy||disabled} onClick={()=>void readHistory()}>查看历史内容</Button></div>{historyBusy&&<p role="status" className="mt-3 text-sm">正在读取历史修订…</p>}{historyError&&<p role="alert" className="mt-3 text-sm text-destructive">{historyError}</p>}{history&&<pre className="mt-3 max-h-80 overflow-auto whitespace-pre-wrap rounded-lg bg-muted p-3 text-xs">{history}</pre>}</section>
 </>}
 </main></div>
}
