import { useEffect, useRef, useState, useSyncExternalStore } from "react"
import { Button } from "@/components/ui/button"
import { browserActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import type { WaitRecoveryOffer } from "../../../../packages/api-client/src/marketing-quotes"
import { WaitRecoveryStore } from "../../../../packages/api-client/src/wait-recovery-store"

const units: Record<WaitRecoveryOffer["unit"], string> = { image: "张", second: "秒", shot: "个镜头", request: "次", call: "次", unit: "份" }
const localTime = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" })

function displayTime(value: string) {
  const date = new Date(value)
  return Number.isFinite(date.getTime()) ? localTime.format(date) : "时间待核对"
}

export function TaskWaitRecovery({ workspaceId, projectId, sessionScope, disabled, selected }: {
  workspaceId: string
  projectId: string
  sessionScope: string
  disabled: boolean
  selected?: { taskId: string }
}) {
  const [store] = useState(() => new WaitRecoveryStore(workspaceId, projectId, () => browserActionRecovery(sessionScope, ["wait-recovery", projectId])))
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const opened = useRef<typeof selected>(undefined)
  useEffect(() => { void store.activate(); return () => store.dispose() }, [store])
  useEffect(() => {
    if (!selected || opened.current === selected || store.snapshot().busy) return
    opened.current = selected
    void store.choose(selected.taskId, "task_status")
  }, [selected, state.busy, store])
  const blocked = disabled || state.busy || state.recoveryBlocked
  if (!selected && !state.busy && !state.error && !state.items.length && !state.nextCursor && !state.taskId && !state.receipt && !state.recovering) return null

  return <section id="task-wait-recovery" aria-label="到期任务" aria-busy={state.busy} className="space-y-4 rounded-2xl border p-5">
    <h2 className="font-semibold">到期任务</h2>
    {state.error && <p role="alert" className="text-sm text-destructive">{state.error}</p>}
    {state.receipt && <p role="status" className="break-all text-sm">已确认余量预占，原任务 {state.receipt.videoTaskId} 已排队。</p>}
    {state.recovering ? <Button variant="outline" disabled={blocked} onClick={() => void store.retry()}>
      {state.recovering === "confirmation" ? "核对原确认" : "恢复原报价"}
    </Button> : state.taskId ? <div className="space-y-3">
      <p className="break-all text-sm text-muted-foreground">原任务 {state.taskId}</p>
        {state.offer && <div className="space-y-1">
          <p className="text-sm font-medium">{state.offer.capability === "image.generate" ? "关键帧" : "视频镜头"} · {state.offer.quantity} {units[state.offer.unit]}</p>
          {state.offer.storyboardRevision && <p className="text-sm text-muted-foreground">按已确认分镜修订 {state.offer.storyboardRevision} 制作正片。</p>}
          <p className="text-sm text-muted-foreground">沿用原任务和已完成产物。</p>
        </div>}
        {state.quote ? <div className="space-y-3 rounded-xl bg-muted p-4">
          <p className="font-medium">最高预占 {state.quote.maxCredits} Credits</p>
          <p className="text-sm text-muted-foreground">报价到期时间 <time dateTime={state.quote.expiresAt}>{displayTime(state.quote.expiresAt)}</time></p>
          {state.quote.status === "open" && <Button disabled={blocked} onClick={() => void store.confirm()}>确认预占并续跑</Button>}
          {state.quote.status === "expired" && <p role="status" className="text-sm">报价已过期，请返回重新核对余量。</p>}
          {state.quote.status === "confirmed" && <p role="status" className="text-sm">该报价已确认，请返回刷新任务。</p>}
        </div> : state.offer && <Button disabled={blocked} onClick={() => void store.requestQuote()}>获取余量报价</Button>}
        <div><Button variant="outline" disabled={state.busy || state.recoveryBlocked} onClick={() => store.dismiss()}>返回到期任务</Button></div>
    </div> : <>
      {!!state.items.length && <ul className="divide-y rounded-xl border">
        {state.items.map(item => <li key={item.videoTaskId} className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="min-w-0 space-y-1">
            <p className="text-sm font-medium">用户未继续</p>
            <p className="break-all text-xs text-muted-foreground">{item.videoTaskId} · <time dateTime={item.expiredAt}>{displayTime(item.expiredAt)}</time></p>
          </div>
          <Button variant="outline" disabled={state.busy} onClick={() => void store.choose(item.videoTaskId)}>核对余量</Button>
        </li>)}
      </ul>}
      <div className="flex flex-wrap gap-3">
        {state.error && !state.recoveryBlocked && <Button variant="outline" disabled={state.busy} onClick={() => void store.load()}>重试读取到期任务</Button>}
        {state.nextCursor && <Button variant="outline" disabled={state.busy} onClick={() => void store.load(true)}>加载更多到期任务</Button>}
      </div>
    </>}
    {state.busy && <p role="status" className="text-sm text-muted-foreground">正在核对到期任务…</p>}
  </section>
}
