"use client"

import { useCallback, useEffect, useState, useSyncExternalStore } from "react"
import { Send } from "lucide-react"
import { Input } from "@/components/ui/input"
import { Button } from "@/components/ui/button"
import { MarketingTotalQuoteCard } from "./marketing-total-quote"
import { MarketingRequestStore } from "../../../../packages/api-client/src/marketing-request-store"
import { marketingRequestStatusLabels, type MarketingRequestInput } from "../../../../packages/api-client/src/marketing-requests"
import { browserActionRecovery, clearProjectActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { useMerchantSessionScope } from "../auth/merchant-session-context"

export function MarketingRequestSubmit({ workspaceId, input, denied=false }: { workspaceId: string; input: MarketingRequestInput | null; denied?: boolean }) {
  return <Submission key={workspaceId} workspaceId={workspaceId} input={input} denied={denied} />
}

function Submission({ workspaceId, input, denied=false }: { workspaceId: string; input: MarketingRequestInput | null; denied?: boolean }) {
  const scope = useMerchantSessionScope()
  const [licenseRegion,setLicenseRegion]=useState("")
  const [quotePending,setQuotePending]=useState(true)
  const [store] = useState(() => new MarketingRequestStore(workspaceId, undefined, () => {
    const recovery=browserActionRecovery(scope,["request"])
    return {...recovery,clear(){const original=recovery.read() as {projectId?:string}|null;if(original?.projectId)clearProjectActionRecovery(window.sessionStorage,scope,original.projectId);recovery.clear()}}
  }))
  const onAccessLost=useCallback(()=>{store.invalidate();return true},[store])
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  useEffect(() => { void store.loadProjects(); return () => store.dispose() }, [store])
  useEffect(()=>{if(denied)store.invalidate()},[denied,store])
  if(denied||state.denied)return <div role="status" className="space-y-3 text-sm"><p>原营销操作上下文已停用，请重新核对访问权限。</p>{!denied&&<Button variant="outline" disabled={state.loading} onClick={()=>void store.loadProjects()}>重试读取项目</Button>}</div>
  const fixed = state.recoveryBlocked || state.submitting || state.recovering || !!state.receipt
  const canSend = !state.recoveryBlocked && !state.submitting && !state.receipt && (state.recovering || (!state.projectError && !!input && !!state.projectId && /^[A-Z]{2}$/.test(licenseRegion) && !state.loading))
  return <section aria-label="发送营销请求" className="space-y-3 rounded-2xl border p-5">
    <h2 className="font-semibold">发送营销请求</h2>
    <p className="text-sm text-muted-foreground">选择所属项目后发送已保存的输入。发送只建立请求；确认总报价前不会开始制作或预占 Credits。</p>
    <div className="flex flex-wrap items-end gap-3">
      <label className="grid min-w-52 gap-2 text-sm">所属项目
        <select aria-label="营销请求所属项目" value={state.projectId} disabled={fixed || state.loading || !!state.projectError} onChange={event => store.selectProject(event.target.value)} className="h-9 rounded-lg border bg-background px-3">
          <option value="">请选择本空间项目</option>
          {state.projects.map(project => <option key={project.id} value={project.id}>{project.name}</option>)}
        </select>
      </label>
      <label className="grid gap-2 text-sm">推广许可地域
        <Input aria-label="营销请求推广许可地域" placeholder="请填写两位大写码，如 CN" maxLength={2} value={licenseRegion} disabled={fixed} onValueChange={value=>setLicenseRegion(value.toUpperCase())}/>
      </label>
      <Button variant="outline" disabled={fixed || state.loading} onClick={() => void store.loadProjects()}>刷新项目</Button>
      {state.nextCursor && <Button variant="outline" disabled={fixed || state.loading} onClick={() => void store.loadProjects(true)}>加载更多项目</Button>}
      <Button disabled={!canSend} onClick={() => {setQuotePending(true);void store.send(input?{...input,licenseRegion}:null)}}><Send />{state.submitting ? "正在发送…" : state.recovering ? "按原请求重试" : "发送营销请求"}</Button>
    </div>
    {state.loading && <p role="status" className="text-sm text-muted-foreground">正在读取项目…</p>}
    {state.projectError && <p role="alert" className="text-sm text-destructive">{state.projects.length?"未刷新：":""}{state.projectError}</p>}
    {!state.loading && !state.projectError && !state.projects.length && <p className="text-sm text-muted-foreground">暂无可选项目。可先在<a className="text-primary underline" href={`/w/${encodeURIComponent(workspaceId)}/assets/products`}>商品资料</a>中创建项目，再返回刷新。</p>}
    {!input && !state.recovering && !state.receipt && <p className="text-sm text-muted-foreground">请等待草稿保存及当前输入摘要核对通过，再发送。</p>}
    {state.recovering && <p role="status" className="text-sm">重试将恢复原项目、草稿修订 {state.sourceRevision} 、推广地域 {state.sourceLicenseRegion} 的请求；后续编辑仍保留，不能把这次重试改成新请求。</p>}
    {state.error && <p role="alert" className="text-sm text-destructive">{state.error}</p>}
    {state.receipt && <div role="status" className="space-y-3 rounded-lg bg-muted p-4 text-sm">
      <p>请求已受理或恢复，当前状态：{marketingRequestStatusLabels[state.receipt.status]}。草稿修订 {state.sourceRevision} 与推广地域 {state.receipt.licenseRegion??state.sourceLicenseRegion??"旧请求未记录"} 已固定，后续编辑不会覆盖原请求；报价及制作状态以项目中的实际记录为准。</p>
      <div className="flex flex-wrap items-center gap-4">
        <a className="text-primary underline" href={`/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(state.receipt.projectRef)}/storyboard?videoTaskId=${encodeURIComponent(state.receipt.videoTaskId)}`}>前往项目分镜</a>
        <Button variant="outline" disabled={state.recoveryBlocked || quotePending} onClick={() => {store.newRequest();setLicenseRegion("")}}>发送另一条请求</Button>
      </div>
    </div>}
    {state.receipt && <MarketingTotalQuoteCard key={`${workspaceId}:${state.receipt.projectRef}:${state.receipt.videoTaskId}`} workspaceId={workspaceId} projectId={state.receipt.projectRef} taskId={state.receipt.videoTaskId} onPendingChange={setQuotePending} onAccessLost={onAccessLost} />}
  </section>
}
