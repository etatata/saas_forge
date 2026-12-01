"use client"

import { useEffect, useRef, useState } from "react"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { UserSidebar } from "@/components/user-sidebar"
import { Button } from "@/components/ui/button"
import { userAccessLost, notifyUserSessionLoss } from "../../../../packages/api-client/src/user-errors"
import { listUserNotifications, markUserNotificationRead, type UserNotification, type UserNotificationPage } from "../../../../packages/api-client/src/notifications"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"
import { useTranslations } from "next-intl"

const notificationLabels: Record<UserNotification["kind"], string> = {
  completed: "completed",
  needs_input: "needsInput",
  failed: "failed",
  delayed: "delayed",
  cancel_requested: "cancelRequested",
  closed: "closed",
  wait_reminder: "waitReminder",
}

type LoadState = { kind: "loading" | "failed" | "denied" } | { kind: "loaded"; page: UserNotificationPage }

export function NotificationInbox({ workspaceId, locale }: { workspaceId: string; locale: string }) {
  const scope = useUserSessionScope()
  return <InboxContent key={JSON.stringify([scope, workspaceId, locale])} workspaceId={workspaceId} scope={scope} locale={locale} />
}

function InboxContent({ workspaceId, scope, locale }: { workspaceId: string; scope: string; locale: string }) {
  const t = useTranslations("notifications")
  const eventTime = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" })
  const [query, setQuery] = useState({ cursor: "", revision: 0 })
  const [state, setState] = useState<LoadState>({ kind: "loading" })
  const [marking, setMarking] = useState("")
  const [markFailed, setMarkFailed] = useState("")
  const write = useRef<AbortController | null>(null)

  useEffect(() => {
    if (!scope) return
    const read = new AbortController()
    void listUserNotifications(workspaceId, query.cursor, read.signal).then(page => {
      if (!read.signal.aborted) setState({ kind: "loaded", page })
    }).catch(error => {
      if (read.signal.aborted) return
      setState({ kind: userAccessLost(error) ? "denied" : "failed" })
      notifyUserSessionLoss(error)
    })
    return () => {
      read.abort()
      write.current?.abort()
      write.current = null
    }
  }, [query, scope, workspaceId])

  function load(cursor: string) {
    setState({ kind: "loading" })
    setMarkFailed("")
    setQuery(current => ({ cursor, revision: current.revision + 1 }))
  }

  async function markRead(id: string) {
    if (write.current) return
    const controller = new AbortController()
    write.current = controller
    setMarking(id)
    setMarkFailed("")
    try {
      const { readAt } = await markUserNotificationRead(workspaceId, id, controller.signal)
      if (controller.signal.aborted) return
      setState(current => current.kind === "loaded" ? {
        kind: "loaded",
        page: { ...current.page, items: current.page.items.map(item => item.id === id ? { ...item, readAt } : item) },
      } : current)
    } catch (error) {
      if (controller.signal.aborted) return
      if (userAccessLost(error)) setState({ kind: "denied" })
      else setMarkFailed(id)
      notifyUserSessionLoss(error)
    } finally {
      if (write.current === controller) {
        write.current = null
        setMarking("")
      }
    }
  }

  const workspacePath = userWorkspacePath(locale, workspaceId)
  const taskPath = `${workspacePath}/ai/runs`
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <UserSidebar locale={locale} workspaceId={workspaceId} section="notifications" />
    <main className="w-full max-w-5xl space-y-6 p-6 lg:p-10">
      <h1 className="text-3xl font-semibold tracking-tight">{t("title")}</h1>
      {state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">{t("loading")}</p>}
      {state.kind === "denied" && <p role="alert" className="text-sm text-destructive">{t("accessDenied")} <a href={userAppPath(locale)} className="underline">{t("backToWorkspace")}</a></p>}
      {state.kind === "failed" && <div className="space-y-3"><p role="alert" className="text-sm text-destructive">{t("loadFailed")}</p><Button variant="outline" onClick={() => load(query.cursor)}>{t("retry")}</Button></div>}
      {state.kind === "loaded" && <>
        {state.page.items.length === 0 ? <p className="rounded-xl border p-5 text-sm text-muted-foreground">{t("empty")}</p> :
          <ul aria-label={t("title")} className="divide-y rounded-xl border bg-card">
            {state.page.items.map(item => <li key={item.id} className="flex flex-wrap items-center justify-between gap-4 p-4">
              <div className="min-w-0 space-y-1">
                <h2 className={item.readAt ? "font-medium" : "font-semibold"}>{t(notificationLabels[item.kind])}</h2>
                <p className="text-sm text-muted-foreground"><time dateTime={item.occurredAt}>{eventTime.format(new Date(item.occurredAt))}</time> · {item.readAt ? t("read") : t("unread")}</p>
                {markFailed === item.id && <p role="alert" className="text-sm text-destructive">{t("markFailed")}</p>}
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <a className="text-sm text-primary underline" href={taskPath}>{t("viewRun")}</a>
                {!item.readAt && <Button type="button" size="sm" variant="outline" disabled={!!marking} onClick={() => void markRead(item.id)}>{marking === item.id ? t("marking") : t("markRead")}</Button>}
              </div>
            </li>)}
          </ul>}
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={!!marking} onClick={() => load("")}>{query.cursor ? t("latest") : t("refresh")}</Button>
          {state.page.nextCursor && <Button variant="outline" disabled={!!marking} onClick={() => load(state.page.nextCursor ?? "")}>{t("nextPage")}</Button>}
        </div>
      </>}
    </main>
  </div>
}
