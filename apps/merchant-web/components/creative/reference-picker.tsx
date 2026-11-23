"use client"

import { cycleDialogFocus } from "@/components/ui/dialog-focus"
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { FileImage, X, UploadCloud, LoaderCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { MaterialPreview } from '@/components/assets/materials-library'
import { readProfileImage } from '../../../../packages/api-client/src/profiles'
import { readCharacterFile } from '../../../../packages/api-client/src/characters'
import { ReferencePickerStore, referenceKey, referenceBlock, referencePurposeLabel, type ReferenceCandidate, type ReferencePurpose, type ReferenceKind } from '../../../../packages/api-client/src/reference-picker-store'
const kindLabel:Record<ReferenceKind,string>={file:'素材',product:'商品',store:'门店',brand:'品牌',character:'角色'}
function ReferencePreview({workspaceId,item}:{workspaceId:string;item:ReferenceCandidate}){
 const [url,setURL]=useState('')
 useEffect(()=>{
  if(!item.preview)return
  const request=new AbortController();let objectURL=''
  const p=item.preview
  const read='profileId' in p?readProfileImage(workspaceId,p.profileId,p.versionId,p.fileVersionId,request.signal):readCharacterFile(workspaceId,p.characterId,p.fileVersionId,request.signal)
  void read.then(blob=>{if(!request.signal.aborted){objectURL=URL.createObjectURL(blob);setURL(objectURL)}}).catch(()=>{})
  return()=>{request.abort();if(objectURL)URL.revokeObjectURL(objectURL)}
 },[workspaceId,item])
 if(item.upload&&item.state==='ready')return <div className="max-h-44 overflow-hidden rounded-lg"><MaterialPreview workspaceId={workspaceId} item={item.upload}/></div>
 if(url)return <img src={url} alt={`${item.name} 精确版本预览`} className="h-24 w-full rounded-lg object-contain"/>
 return <div className="flex h-16 items-center gap-2 rounded-lg bg-muted p-3 text-xs text-muted-foreground"><FileImage className="size-5"/>{kindLabel[item.kind]} · {item.mediaKind==='audio'?'音频':item.mediaKind==='video'?'视频':item.preview?'图片预览暂不可用':'文字资料'}</div>
}
type State=ReturnType<ReferencePickerStore['snapshot']>
type PanelProps={state:State;purpose:ReferencePurpose;workspaceId:string;allowedKinds:ReferenceKind[];region:string;onRegion:(value:string)=>void;onKind:(kind:ReferenceKind)=>void;onQuery:(query:string)=>void;onToggle:(item:ReferenceCandidate)=>void;onRemove:(key:string)=>void;onRetry:()=>void;onMore:()=>void;onUpload:(file:File)=>void;onRetryUpload?:()=>void;onApply:()=>void;onClose:()=>void}
export function ReferencePanel({state:s,purpose,workspaceId,allowedKinds,region,onRegion,onKind,onQuery,onToggle,onRemove,onRetry,onMore,onUpload,onRetryUpload,onApply,onClose}:PanelProps){
 const input=useRef<HTMLInputElement>(null);const busy=s.checking||s.uploading
 if(s.denied)return <section className="space-y-4 p-6"><h2 id="reference-picker-title" className="text-xl font-semibold">选择资料与用途</h2><p role="alert">{s.error}</p><Button onClick={onClose}>关闭并返回工作空间</Button></section>
 return <section className="space-y-5 p-6"><header className="flex justify-between gap-4"><div><h2 id="reference-picker-title" className="text-xl font-semibold">选择资料与用途</h2><p className="mt-2 text-sm text-muted-foreground">仅当前空间 · {referencePurposeLabel[purpose]}</p></div><Button type="button" variant="ghost" size="icon" aria-label="关闭资料选择器" onClick={onClose}><X/></Button></header>
 {allowedKinds.includes('file')&&<section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-muted/20 p-4"><p className="text-sm">上传后仍须验证与核对许可，不会自动选入。</p><input ref={input} type="file" aria-label="选择文件上传" accept="image/png,image/jpeg,audio/wav,video/mp4" hidden disabled={busy} onChange={e=>{const file=e.target.files?.[0];e.target.value='';if(file)onUpload(file)}}/><Button type="button" variant="outline" disabled={busy} onClick={()=>input.current?.click()}><UploadCloud/>{s.uploading?'上传并验证中…':'选择文件上传'}</Button></section>}
 <nav aria-label="选择资料分类" className="flex flex-wrap gap-2">{allowedKinds.map(kind=><Button key={kind} type="button" variant={s.kind===kind?'default':'outline'} disabled={busy} onClick={()=>onKind(kind)}>{kindLabel[kind]}</Button>)}</nav>
 <div className="flex flex-wrap gap-3"><Input aria-label="搜索当前空间资料" placeholder="搜索当前空间的名称" value={s.query} disabled={busy} onValueChange={onQuery}/><label className="flex shrink-0 items-center gap-2 text-sm">核对许可地域<Input aria-label="核对许可地域" value={region} maxLength={2} disabled={busy} onValueChange={value=>onRegion(value.toUpperCase())} className="w-20"/></label></div>
 <div className="rounded-xl border border-amber-500/30 bg-amber-50/60 p-3 text-sm"><p>当前图片生成方式只读取已核对的文字事实，不支持商品或角色视觉参考；不会把图片自动降为文字。</p><p className="mt-2">每镜头仅一张视频首帧；音轨仅用于成片合成。技术就绪和候选核对均不授予制作权。</p></div>
 {s.notice&&<p role="status" className="text-sm">{s.notice}</p>}{s.error&&<div role="alert" className="space-y-2 rounded-lg border p-3 text-sm"><p>{s.error}</p><Button type="button" variant="outline" disabled={busy} onClick={onRetry}>重读列表与核对</Button></div>}
 {s.uploadRetryAvailable&&<Button type="button" variant="outline" disabled={busy} onClick={onRetryUpload}>重试原上传</Button>}
 <div className="grid gap-5 md:grid-cols-[minmax(0,1fr)_260px]"><section aria-label="资料结果" className="space-y-3">{s.loading?<p role="status" className="flex gap-2 text-sm"><LoaderCircle className="size-4 animate-spin"/>正在读取当前空间资料…</p>:!s.error&&!s.items.length?<p className="rounded-xl bg-muted p-4 text-sm">没有匹配的资料；可调整搜索或分类。</p>:null}<ul className="grid gap-3 sm:grid-cols-2">{s.items.map(item=>{
 const key=referenceKey(item),reason=referenceBlock(item,purpose),selected=s.selected.some(i=>referenceKey(i)===key)
 return <li key={key} className="space-y-2 rounded-xl border p-3"><ReferencePreview workspaceId={workspaceId} item={item}/><label className="flex items-start gap-2 text-sm"><input type="checkbox" aria-label={`选择 ${item.name}`} disabled={!!reason||busy||s.loading} checked={selected} onChange={()=>onToggle(item)}/><span className="min-w-0"><strong className="break-words">{item.name}</strong><span className="mt-1 block text-xs text-muted-foreground">{kindLabel[item.kind]} · 修订 {item.revision}</span></span></label><p className="break-all text-xs text-muted-foreground">精确版本 {item.versionId||'尚无可用版本'}</p><p className="text-xs">{reason||`用于 ${referencePurposeLabel[purpose]} · 应用前核对许可`}</p></li>
 })}</ul>{s.nextCursor&&<Button type="button" variant="outline" disabled={busy||s.loading} onClick={onMore}>加载更多资料</Button>}</section>
 <aside aria-label="已选候选" className="space-y-3 rounded-xl border bg-muted/20 p-4"><h3 className="font-semibold">已选 {s.selected.length} 项候选</h3><p className="text-xs text-muted-foreground">取消不改原输入；移除不删除资产。旧版本不会自动更新。</p>{s.selected.map(item=><div key={referenceKey(item)} className="space-y-1 border-t pt-3 text-sm"><div className="flex justify-between gap-2"><span>{item.name}</span><button type="button" disabled={busy} className="text-primary underline" onClick={()=>onRemove(referenceKey(item))}>移除</button></div><p className="break-all text-xs text-muted-foreground">{kindLabel[item.kind]} · {item.versionId}</p><p className="text-xs">{referencePurposeLabel[purpose]}</p>{item.kind!=='file'&&item.kind!=='character'&&<a className="text-xs text-primary underline" href={`/w/${workspaceId}/assets/${item.kind==='product'?'products':item.kind==='store'?'stores':'brands'}`}>在资料页查看差异并明确采纳至项目</a>}</div>)}</aside></div>
 <footer className="space-y-3 border-t pt-4"><p className="text-xs leading-5 text-muted-foreground">仅更新草稿或分镜候选，不发送、不报价、不扣费。项目资料采纳仍须展示差异并明确确认，候选不会改变原项目快照、已确认分镜或报价。</p><div className="flex justify-end gap-3"><Button type="button" variant="outline" onClick={onClose}>取消</Button><Button type="button" disabled={busy||s.loading||!!s.error||(!s.selected.length&&purpose!=='facts')||!/^[A-Z]{2}$/.test(region)||s.selected.some(i=>referenceBlock(i,purpose))} onClick={onApply}>{s.checking?'正在核对精确候选…':'使用所选资料'}</Button></div></footer></section>
}
function PickerDialog({workspaceId,purpose,initial,allowedKinds,region:initialRegion,onApply,onClose}:{workspaceId:string;purpose:ReferencePurpose;initial:ReferenceCandidate[];allowedKinds:ReferenceKind[];region:string;onApply:(items:ReferenceCandidate[])=>void;onClose:()=>void}){
 const [seed]=useState(initial);const [store]=useState(()=>new ReferencePickerStore(workspaceId,purpose,initial));const s=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot);const [query,setQuery]=useState('');const [kind,setKind]=useState(allowedKinds[0]);const [region,setRegion]=useState(initialRegion);const dialog=useRef<HTMLDialogElement>(null);const alive=useRef(true)
 useEffect(()=>{alive.current=true;store.activate(seed);dialog.current?.showModal();return()=>{alive.current=false;store.dispose()}},[store,seed]);useEffect(()=>{const timer=setTimeout(()=>void store.load(kind,query),180);return()=>clearTimeout(timer)},[store,kind,query])
 const close=()=>{alive.current=false;store.dispose();onClose()}
 return <dialog ref={dialog} onKeyDown={cycleDialogFocus} aria-labelledby="reference-picker-title" onCancel={e=>{e.preventDefault();close()}} onClose={close} className="m-auto max-h-[92vh] w-[min(96vw,1050px)] overflow-y-auto rounded-2xl border bg-background p-0 text-foreground shadow-xl backdrop:bg-black/40"><ReferencePanel state={s} workspaceId={workspaceId} purpose={purpose} allowedKinds={allowedKinds} region={region} onRegion={setRegion} onKind={value=>{store.search(value,query);setKind(value)}} onQuery={value=>{store.search(kind,value);setQuery(value)}} onToggle={item=>store.toggle(item)} onRemove={key=>store.remove(key)} onRetry={()=>void store.load(kind,query)} onMore={()=>void store.load(kind,query,true)} onUpload={file=>void store.upload(file)} onRetryUpload={()=>void store.retryUpload()} onClose={close} onApply={()=>void store.confirm(region).then(items=>{if(items&&alive.current){onApply(items);close()}})}/></dialog>
}
export function ReferencePicker({workspaceId,purpose,label,initial=[],allowedKinds,region='CN',disabled=false,onApply}:{workspaceId:string;purpose:ReferencePurpose;label:string;initial?:ReferenceCandidate[];allowedKinds:ReferenceKind[];region?:string;disabled?:boolean;onApply:(items:ReferenceCandidate[])=>void}){
 const [open,setOpen]=useState(false);const trigger=useRef<HTMLButtonElement>(null);const close=()=>{setOpen(false);queueMicrotask(()=>trigger.current?.focus())}
 return <><Button ref={trigger} type="button" variant="outline" disabled={disabled} aria-haspopup="dialog" onClick={()=>setOpen(true)}>{label}</Button>{open&&<PickerDialog key={`${workspaceId}:${purpose}`} workspaceId={workspaceId} purpose={purpose} initial={initial} allowedKinds={allowedKinds} region={region} onApply={onApply} onClose={close}/>}</>
}
