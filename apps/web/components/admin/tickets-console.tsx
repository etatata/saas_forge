"use client"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { useRef, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminTicket, type AdminTicketAttributionInput, type AdminTicketInput } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const causes: Record<AdminTicketAttributionInput["cause"], string> = {
  input_authorization: "输入或授权", balance_budget: "余额或预算", parameter_capability: "参数或能力",
  rate_limit: "限流", provider_service: "供应商服务", network_timeout: "网络或超时",
  content_review: "内容审核", media_processing: "媒体处理或合成", storage_persistence: "存储或落盘",
  internal_execution: "内部执行", user_canceled: "用户取消", unknown: "未知",
}
const selectClass = "h-9 rounded-md border bg-background px-2 text-sm"

function useTicketSubmission() {
  const attempt = useRef<{ fingerprint: string; key: string } | null>(null)
  const running = useRef(false)
  const [pending, setPending] = useState(false)
  const [feedback, setFeedback] = useState<{ text: string; failed: boolean } | null>(null)
  async function submit(input: unknown, send: (key: string) => Promise<string>) {
    if (running.current) return
    running.current = true
    setPending(true)
    setFeedback(null)
    const fingerprint = JSON.stringify(input)
    if (attempt.current?.fingerprint !== fingerprint) attempt.current = { fingerprint, key: crypto.randomUUID() }
    try {
      const text = await send(attempt.current.key)
      setFeedback({ text, failed: false })
    } catch (error) {
      setFeedback({ text: errorMessage(error), failed: true })
    } finally {
      running.current = false
      setPending(false)
    }
  }
  return { submit, pending, feedback }
}

function Feedback({ feedback }: { feedback: ReturnType<typeof useTicketSubmission>["feedback"] }) {
  return feedback && <p role={feedback.failed ? "alert" : "status"} className={feedback.failed ? "text-sm text-destructive" : "text-sm"}>{feedback.text}</p>
}

export function WorkspaceTicketList({ workspaceId }: { workspaceId: string }) {
  const tickets = useConsoleLoad(signal => adminConsoleAPI.tickets(workspaceId, "", signal), workspaceId)
  return <section className="space-y-2">
    <h3 className="text-sm font-semibold">关联工单</h3>
    <LoadState state={tickets.state} permission="ops_ticket.read" onRetry={tickets.reload}>{data => <>
      {data.items.length === 0 ? <Empty>此空间暂无工单。</Empty> : <ul className="space-y-1 text-sm">
        {data.items.map(ticket => <li key={ticket.id}>{ticket.title} · {formatTime(ticket.dueAt)}</li>)}
      </ul>}
      <Link href={`/admin/tickets?workspaceId=${encodeURIComponent(workspaceId)}`} className="text-sm text-primary underline">查看空间工单</Link>
    </>}</LoadState>
  </section>
}

export function TicketsConsole({ workspaceId, taskId, failureRevision }: { workspaceId: string; taskId: string; failureRevision: string }) {
  const { permissions } = useAdminSession()
  const router = useRouter()
  const canRead = permissions.includes("ops_ticket.read")
  const tickets = useConsoleLoad(canRead ? signal => adminConsoleAPI.tickets(workspaceId, taskId, signal) : null, JSON.stringify([workspaceId, taskId]))
  if (!canRead) return <Forbidden permission="ops_ticket.read" />
  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const query = new URLSearchParams()
    const data = new FormData(event.currentTarget)
    for (const field of ["workspaceId", "taskId"] as const) {
      const value = String(data.get(field) ?? "").trim()
      if (value) query.set(field, value)
    }
    router.push(query.size ? `/admin/tickets?${query}` : "/admin/tickets")
  }
  return <div className="space-y-5">
    {taskId && permissions.includes("video_task.read") &&
      <Link href={`/admin/video-tasks/${encodeURIComponent(taskId)}`} className="text-sm text-primary underline">返回视频任务</Link>}
    <h1 className="text-2xl font-semibold">工单</h1>
    <form onSubmit={filter} className="flex flex-wrap items-end gap-3 rounded-xl border p-4">
      <label className="grid gap-1 text-sm">空间 ID<Input name="workspaceId" defaultValue={workspaceId} /></label>
      <label className="grid gap-1 text-sm">任务 ID<Input name="taskId" defaultValue={taskId} /></label>
      <Button type="submit">查询</Button>
      <Button variant="outline" type="button" onClick={tickets.reload}>刷新</Button>
    </form>
    {permissions.includes("ops_ticket.manage") && <CreateTicket workspaceId={workspaceId} taskId={taskId} reload={tickets.reload} />}
    <LoadState state={tickets.state} permission="ops_ticket.read" onRetry={tickets.reload}>{data =>
      data.items.length === 0 ? <Empty>没有符合条件的工单。</Empty> : <div className="space-y-3">
        {data.items.map(ticket => <article key={ticket.id} className="space-y-3 rounded-xl border p-4">
          <h2 className="font-semibold">{ticket.title}</h2>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <Detail label="空间 ID">{ticket.workspaceId}</Detail>
            <Detail label="任务 ID">{ticket.taskId || "—"}</Detail>
            <Detail label="类型">{ticket.kind === "quality" ? "质量" : "运营"}</Detail>
            <Detail label="责任人 ID">{ticket.ownerId}</Detail>
            <Detail label="下一步">{ticket.nextStep}</Detail>
            <Detail label="时限">{formatTime(ticket.dueAt)}</Detail>
          </dl>
          {ticket.taskId && <TicketAttribution ticket={ticket} canAttribute={permissions.includes("ops_ticket.attribute")}
            failureRevision={taskId === ticket.taskId ? failureRevision : ""} />}
        </article>)}
      </div>
    }</LoadState>
  </div>
}

function CreateTicket({ workspaceId, taskId, reload }: { workspaceId: string; taskId: string; reload: () => void }) {
  const action = useTicketSubmission()
  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const input: AdminTicketInput = {
      workspaceId: String(data.get("workspace")).trim(),
      taskId: String(data.get("task")).trim() || undefined,
      kind: data.get("kind") === "quality" ? "quality" : "operations",
      title: String(data.get("title")).trim(),
      nextStep: String(data.get("nextStep")).trim(),
      dueAt: new Date(String(data.get("dueAt"))).toISOString(),
    }
    void action.submit(input, async key => {
      const ticket = await adminConsoleAPI.createTicket(input, key)
      reload()
      return `已创建工单「${ticket.title}」`
    })
  }
  return <form onSubmit={onSubmit} className="space-y-3 rounded-xl border p-4">
    <h2 className="font-semibold">创建工单</h2>
    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <label className="grid gap-1 text-sm">关联空间<Input name="workspace" required defaultValue={workspaceId} /></label>
      <label className="grid gap-1 text-sm">关联任务<Input name="task" defaultValue={taskId} /></label>
      <label className="grid gap-1 text-sm">类型<select name="kind" className={selectClass}><option value="operations">运营</option><option value="quality">质量</option></select></label>
      <label className="grid gap-1 text-sm">标题<Input name="title" required maxLength={120} /></label>
      <label className="grid gap-1 text-sm">下一步<Input name="nextStep" required maxLength={240} /></label>
      <label className="grid gap-1 text-sm">时限<Input type="datetime-local" name="dueAt" required /></label>
    </div>
    <Button type="submit" disabled={action.pending}>创建工单</Button>
    <Feedback feedback={action.feedback} />
  </form>
}

function TicketAttribution({ ticket, failureRevision, canAttribute }: { ticket: AdminTicket; failureRevision: string; canAttribute: boolean }) {
  const action = useTicketSubmission()
  const [open, setOpen] = useState(false)
  const history = useConsoleLoad(open ? signal => adminConsoleAPI.ticketAttributions(ticket.id, failureRevision, signal) : null,
    JSON.stringify([ticket.id, failureRevision]))
  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const cause = String(data.get("cause")) as AdminTicketAttributionInput["cause"]
    const input = { failureRevision: String(data.get("revision")).trim(), cause, evidenceRef: String(data.get("evidence")).trim() }
    void action.submit(input, async key => {
      const receipt = await adminConsoleAPI.attributeTicket(ticket.id, input, key)
      history.reload()
      return `已为失败修订 ${receipt.failureRevision} 追加「${causes[receipt.cause]}」归因`
    })
  }
  return <details className="rounded-lg border p-3" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer text-sm font-medium">{canAttribute ? "追加失败主因" : "查看失败归因"}</summary>
    {open && <div className="mt-3 space-y-2">
      <h3 className="text-sm font-medium">归因历史</h3>
      <LoadState state={history.state} permission="ops_ticket.read" onRetry={history.reload}>{data =>
        data.items.length === 0 ? <p className="text-sm text-muted-foreground">暂无归因记录。</p> :
          <ul className="space-y-2 text-sm">{data.items.map(item =>
            <li key={item.id} className="break-words">
              修订 {item.failureRevision} · {causes[item.cause]} · {item.evidenceRef} · {item.actorId} · {formatTime(item.recordedAt)}
            </li>)}</ul>
      }</LoadState>
    </div>}
    {canAttribute && <form onSubmit={onSubmit} className="mt-3 space-y-3">
      <div className="grid gap-3 sm:grid-cols-3">
        <label className="grid gap-1 text-sm">失败修订<Input name="revision" pattern="[1-9][0-9]{0,18}" required defaultValue={failureRevision} /></label>
        <label className="grid gap-1 text-sm">主因<select name="cause" className={selectClass} required defaultValue="">
          <option value="" disabled>选择主因</option>
          {Object.entries(causes).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
        </select></label>
        <label className="grid gap-1 text-sm">证据标识<Input name="evidence" required maxLength={128} pattern={"[A-Za-z0-9][A-Za-z0-9_.:\\-]{0,127}"} /></label>
      </div>
      <Button type="submit" disabled={action.pending}>追加主因</Button>
      <Feedback feedback={action.feedback} />
    </form>}
  </details>
}
