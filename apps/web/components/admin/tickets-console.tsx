"use client"

import { adminLocalePath } from "@/lib/admin-locale"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { useRef, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminTicket, type AdminTicketAttributionInput, type AdminTicketInput } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

const causes: Record<AdminTicketAttributionInput["cause"], string> = {
  input_authorization: "tickets.cause.inputAuthorization", balance_budget: "tickets.cause.balanceBudget", parameter_capability: "tickets.cause.parameterCapability",
  rate_limit: "tickets.cause.rateLimit", provider_service: "tickets.cause.providerService", network_timeout: "tickets.cause.networkTimeout",
  content_review: "tickets.cause.contentReview", media_processing: "tickets.cause.mediaProcessing", storage_persistence: "tickets.cause.storagePersistence",
  internal_execution: "tickets.cause.internalExecution", user_canceled: "tickets.cause.userCanceled", unknown: "tickets.cause.unknown",
}
const selectClass = "h-9 rounded-md border bg-background px-2 text-sm"

function useTicketSubmission() {
  const { locale } = useAdminCopy()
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
      setFeedback({ text: errorMessage(error, locale), failed: true })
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
  const { locale, t } = useAdminCopy()
  const tickets = useConsoleLoad(signal => adminConsoleAPI.tickets(workspaceId, "", signal), workspaceId)
  return <section className="space-y-2">
    <h3 className="text-sm font-semibold">{t("tickets.related")}</h3>
    <LoadState state={tickets.state} permission="ops_ticket.read" onRetry={tickets.reload}>{data => <>
      {data.items.length === 0 ? <Empty>{t("tickets.emptyWorkspace")}</Empty> : <ul className="space-y-1 text-sm">
        {data.items.map(ticket => <li key={ticket.id}>{ticket.title} · {formatTime(ticket.dueAt, locale)}</li>)}
      </ul>}
      <Link href={`${adminLocalePath(locale, "tickets")}?workspaceId=${encodeURIComponent(workspaceId)}`} className="text-sm text-primary underline">{t("tickets.viewWorkspace")}</Link>
    </>}</LoadState>
  </section>
}

export function TicketsConsole({ workspaceId, taskId, failureRevision }: { workspaceId: string; taskId: string; failureRevision: string }) {
  const { permissions } = useAdminSession()
  const { locale, t } = useAdminCopy()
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
    router.push(query.size ? `${adminLocalePath(locale, "tickets")}?${query}` : adminLocalePath(locale, "tickets"))
  }
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold">{t("tickets.title")}</h1>
    <form onSubmit={filter} className="flex flex-wrap items-end gap-3 rounded-xl border p-4">
      <label className="grid gap-1 text-sm">{t("tickets.workspaceId")}<Input name="workspaceId" defaultValue={workspaceId} /></label>
      <label className="grid gap-1 text-sm">{t("tickets.taskId")}<Input name="taskId" defaultValue={taskId} /></label>
      <Button type="submit">{t("tickets.query")}</Button>
      <Button variant="outline" type="button" onClick={tickets.reload}>{t("tickets.refresh")}</Button>
    </form>
    {permissions.includes("ops_ticket.manage") && <CreateTicket workspaceId={workspaceId} taskId={taskId} reload={tickets.reload} />}
    <LoadState state={tickets.state} permission="ops_ticket.read" onRetry={tickets.reload}>{data =>
      data.items.length === 0 ? <Empty>{t("tickets.empty")}</Empty> : <div className="space-y-3">
        {data.items.map(ticket => <article key={ticket.id} className="space-y-3 rounded-xl border p-4">
          <h2 className="font-semibold">{ticket.title}</h2>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <Detail label={t("tickets.workspaceId")}>{ticket.workspaceId}</Detail>
            <Detail label={t("tickets.taskId")}>{ticket.taskId || "—"}</Detail>
            <Detail label={t("tickets.kind")}>{ticket.kind === "quality" ? t("tickets.kind.quality") : t("tickets.kind.operations")}</Detail>
            <Detail label={t("tickets.ownerId")}>{ticket.ownerId}</Detail>
            <Detail label={t("tickets.nextStep")}>{ticket.nextStep}</Detail>
            <Detail label={t("tickets.dueAt")}>{formatTime(ticket.dueAt, locale)}</Detail>
          </dl>
          {ticket.taskId && <TicketAttribution ticket={ticket} canAttribute={permissions.includes("ops_ticket.attribute")}
            failureRevision={taskId === ticket.taskId ? failureRevision : ""} />}
        </article>)}
      </div>
    }</LoadState>
  </div>
}

function CreateTicket({ workspaceId, taskId, reload }: { workspaceId: string; taskId: string; reload: () => void }) {
  const { t } = useAdminCopy()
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
      return t("tickets.created", { title: ticket.title })
    })
  }
  return <form onSubmit={onSubmit} className="space-y-3 rounded-xl border p-4">
    <h2 className="font-semibold">{t("tickets.create")}</h2>
    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <label className="grid gap-1 text-sm">{t("tickets.relatedWorkspace")}<Input name="workspace" required defaultValue={workspaceId} /></label>
      <label className="grid gap-1 text-sm">{t("tickets.relatedTask")}<Input name="task" defaultValue={taskId} /></label>
      <label className="grid gap-1 text-sm">{t("tickets.kind")}<select name="kind" className={selectClass}><option value="operations">{t("tickets.kind.operations")}</option><option value="quality">{t("tickets.kind.quality")}</option></select></label>
      <label className="grid gap-1 text-sm">{t("tickets.ticketTitle")}<Input name="title" required maxLength={120} /></label>
      <label className="grid gap-1 text-sm">{t("tickets.nextStep")}<Input name="nextStep" required maxLength={240} /></label>
      <label className="grid gap-1 text-sm">{t("tickets.dueAt")}<Input type="datetime-local" name="dueAt" required /></label>
    </div>
    <Button type="submit" disabled={action.pending}>{t("tickets.create")}</Button>
    <Feedback feedback={action.feedback} />
  </form>
}

function TicketAttribution({ ticket, failureRevision, canAttribute }: { ticket: AdminTicket; failureRevision: string; canAttribute: boolean }) {
  const { locale, t } = useAdminCopy()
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
      return t("tickets.attributed", { revision: receipt.failureRevision, cause: t(causes[receipt.cause]) })
    })
  }
  return <details className="rounded-lg border p-3" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer text-sm font-medium">{canAttribute ? t("tickets.attribute") : t("tickets.viewAttribution")}</summary>
    {open && <div className="mt-3 space-y-2">
      <h3 className="text-sm font-medium">{t("tickets.attributionHistory")}</h3>
      <LoadState state={history.state} permission="ops_ticket.read" onRetry={history.reload}>{data =>
        data.items.length === 0 ? <p className="text-sm text-muted-foreground">{t("tickets.emptyAttribution")}</p> :
          <ul className="space-y-2 text-sm">{data.items.map(item =>
            <li key={item.id} className="break-words">
              {t("tickets.revision")} {item.failureRevision} · {t(causes[item.cause])} · {item.evidenceRef} · {item.actorId} · {formatTime(item.recordedAt, locale)}
            </li>)}</ul>
      }</LoadState>
    </div>}
    {canAttribute && <form onSubmit={onSubmit} className="mt-3 space-y-3">
      <div className="grid gap-3 sm:grid-cols-3">
        <label className="grid gap-1 text-sm">{t("tickets.revision")}<Input name="revision" pattern="[1-9][0-9]{0,18}" required defaultValue={failureRevision} /></label>
        <label className="grid gap-1 text-sm">{t("tickets.cause")}<select name="cause" className={selectClass} required defaultValue="">
          <option value="" disabled>{t("tickets.selectCause")}</option>
          {Object.entries(causes).map(([value, label]) => <option value={value} key={value}>{t(label)}</option>)}
        </select></label>
        <label className="grid gap-1 text-sm">{t("tickets.evidence")}<Input name="evidence" required maxLength={128} pattern={"[A-Za-z0-9][A-Za-z0-9_.:\\-]{0,127}"} /></label>
      </div>
      <Button type="submit" disabled={action.pending}>{t("tickets.addCause")}</Button>
      <Feedback feedback={action.feedback} />
    </form>}
  </details>
}
