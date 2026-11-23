"use client"

import { useEffect, useState, useSyncExternalStore } from 'react'
import { Button } from '@/components/ui/button'
import { ProjectLicenseReviewStore, manuallyRemovable } from '../../../../packages/api-client/src/project-license-review'
import type { components } from '../../../../packages/api-client/src/schema'

type Requirement=components['schemas']['LicenseRequirement']
const sourceLabel={legacy:'历史待核对',manual:'手工登记',storyboard:'当前分镜自动'}
const subjectLabel={file:'文件',character:'角色形象',voice:'角色声音'}
const rowKey=(row:Requirement)=>[row.subjectType,row.subjectId,row.purpose,row.region].join(':')
export function ProjectLicenseRequirements({workspaceId,projectId,onChanged,resourceNames,onAccessLost}:{workspaceId:string;projectId:string;onChanged:()=>void;resourceNames:Record<string,string>;onAccessLost?:(error:unknown)=>boolean}) {
  const [store]=useState(()=>new ProjectLicenseReviewStore(workspaceId,projectId,undefined,onAccessLost))
  const state=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot)
  useEffect(()=>{store.activate();void store.load();return()=>store.dispose()},[store])

  return <div className="mt-5 space-y-3 border-t pt-5">
    <div className="flex flex-wrap items-center justify-between gap-3"><h3 className="font-medium">项目许可要求与来源</h3><Button variant="outline" size="sm" disabled={state.busy||state.loading} onClick={()=>void store.load()}>刷新项目许可</Button></div>
    <p className="text-xs text-muted-foreground">历史混存要求保留待人工核对。移除仅影响手工或历史来源；当前分镜自动要求须通过编辑并保存分镜调整。</p>
    {state.loading&&<p role="status" className="text-sm">正在读取许可要求…</p>}
    {state.error&&<p role="alert" className="text-sm text-destructive">{state.error}</p>}
    {state.notice&&<p role="status" className="text-sm">{state.notice}</p>}
    {state.status&&<>{!state.available&&<p role="status" className="text-sm">未刷新：以下为上次读取的要求，核对操作已暂停。</p>}<p className="text-xs text-muted-foreground">当前要求 {state.status.requirements.length} 项 · 项目修订 {state.status.projectRevision} · 最近核对状态：{{none:'尚未检查',stale:'须重新检查',blocked:'未通过',unconfirmed:'通过待确认',confirmed:'已确认'}[state.status.state]}</p>
      {state.status.requirements.length===0?<p className="text-sm text-muted-foreground">当前没有角色或文件许可要求。</p>:<div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead><tr className="border-b"><th className="py-2">依赖</th><th>地域</th><th>来源</th><th>核对操作</th></tr></thead><tbody>{state.status.requirements.map(row=><tr key={rowKey(row)} className="border-b"><td className="max-w-60 break-all py-3 pr-3">{subjectLabel[row.subjectType]} · {resourceNames[`${row.subjectType}:${row.subjectId}`]??"名称未在当前列表中"}<span className="mt-1 block text-xs text-muted-foreground">{row.subjectId}</span></td><td className="pr-3">{row.region}</td><td className="pr-3">{row.sources?.map(source=>sourceLabel[source]).join('、')??'来源待读取'}</td><td>{manuallyRemovable(row)?<Button variant="outline" size="sm" disabled={!state.available||state.busy||state.loading} onClick={()=>store.review(row)}>核对并移除</Button>:<span className="text-xs text-muted-foreground">由分镜维护</span>}</td></tr>)}</tbody></table></div>}
    </>}
    {state.review&&<div className="space-y-3 rounded-xl border p-4"><p className="text-sm">核对 {subjectLabel[state.review.subjectType]} {state.review.subjectId}（{state.review.region}）的手工或历史来源。</p><label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={state.acknowledged} disabled={!state.available||state.busy} onChange={event=>store.acknowledge(event.target.checked)}/>我已核对，该手工或历史要求不再适用于当前项目。仍被分镜使用的自动要求将保留。</label><div className="flex gap-3"><Button variant="outline" disabled={state.busy} onClick={()=>store.cancelReview()}>取消核对</Button><Button disabled={!state.available||state.busy||!state.acknowledged} onClick={()=>void store.remove().then(()=>{if(store.snapshot().available&&store.snapshot().notice)onChanged()})}>移除已核对来源</Button></div></div>}
  </div>
}
