"use client"

import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { storyboardDocuments, type StoryboardContent, type StoryboardDocument } from '../../../../packages/api-client/src/storyboard-documents'
import { creativeError } from "../../../../packages/api-client/src/creative-errors"
import { storyboardChanges } from './storyboard-revisions'

type Props = { workspaceId: string; projectId: string; board: StoryboardDocument; content: StoryboardContent; dirty: boolean; onCompared: (revision: string) => void; onAccessLost?: (error:unknown)=>boolean }
function ImpactList({title,changes}:{title:string;changes:string[]}) {
  return <section className="rounded-2xl border p-5"><h2 className="font-semibold">{title}</h2>
    {changes.length ? <ul className="mt-3 list-disc space-y-1 pl-5 text-sm">{changes.map(change=><li key={change}>{change}</li>)}</ul> : <p className="mt-3 text-sm text-muted-foreground">内容与比较基线一致。</p>}
    <p className="mt-3 text-xs text-muted-foreground">确认将固定当前修订；制作、许可和报价仍须通过各自校验。</p>
  </section>
}
export function StoryboardRevisionImpact(props:Props) {
  if(props.dirty) return <ImpactList title={`本地修改影响（相对已保存修订 ${props.board.revision}）`} changes={storyboardChanges(props.board.content,props.content)}/>
  if(props.board.revision==='1') return null
  return <PreviousRevisionImpact key={props.board.revision} {...props}/>
}
function PreviousRevisionImpact({workspaceId,projectId,board,onCompared,onAccessLost}:Props) {
  const [before,setBefore]=useState<StoryboardDocument|null>(null)
  const [error,setError]=useState('')
  const [attempt,setAttempt]=useState(0)
  const revision=board.revision
  const previousRevision=String(BigInt(revision)-BigInt(1))
  useEffect(()=>{
    const controller=new AbortController()
    void storyboardDocuments.version(workspaceId,projectId,previousRevision,controller.signal).then(previous=>{
      if(controller.signal.aborted)return
      if(previous.revision!==previousRevision||previous.id!==board.id||previous.workspaceId!==workspaceId||previous.projectId!==projectId)throw new Error('对比基线与当前项目不一致，请重试。')
      setBefore(previous);onCompared(revision)
    }).catch(reason=>{if(!controller.signal.aborted&&!onAccessLost?.(reason))setError(creativeError(reason,'分镜对比基线','读取'))})
    return()=>controller.abort()
  },[workspaceId,projectId,revision,previousRevision,board.id,onCompared,onAccessLost,attempt])
  if(error)return <section role="alert" className="rounded-2xl border border-destructive/40 p-5 text-sm"><p>无法核对修订影响：{error}</p><Button className="mt-3" variant="outline" onClick={()=>{setError('');setBefore(null);onCompared('');setAttempt(value=>value+1)}}>重试读取对比基线</Button></section>
  if(!before)return <p role="status" className="rounded-2xl border p-5 text-sm">正在核对修订 {revision} 相对修订 {previousRevision} 的影响…</p>
  return <ImpactList title={`本次修订影响（相对修订 ${previousRevision}）`} changes={storyboardChanges(before.content,board.content)}/>
}
