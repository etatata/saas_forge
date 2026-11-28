"use client"

import { useEffect, useRef, useState } from "react"
import { useMerchantSessionScope } from "@/components/auth/merchant-session-context"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button } from "@/components/ui/button"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { listMerchantNotifications, markMerchantNotificationRead, type MerchantNotification, type MerchantNotificationPage } from "../../../../packages/api-client/src/notifications"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"

const notificationLabels: Record<MerchantNotification["kind"], string> = {
  completed: "制作已完成",
  needs_input: "任务等待处理",
  failed: "制作失败",
  delayed: "制作已超时",
  cancel_requested: "已请求取消",
  closed: "任务已关闭",
  wait_reminder: "等待处理即将到期",
}

const eventTime = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" })

type LoadState = { kind: "loading" | "failed" | "denied" } | { kind: "loaded"; page: MerchantNotificationPage }

export function NotificationInbox({ workspaceId, locale }: { workspaceId: string; locale?: string }) {
  const merchantScope = useMerchantSessionScope()
  const userScope = useUserSessionScope()
  const scope = locale ? userScope : merchantScope
  return <InboxContent key={JSON.stringify([scope, workspaceId, locale])} workspaceId={workspaceId} scope={scope} locale={locale} />
}

function InboxContent({ workspaceId, scope, locale }: { workspaceId: string; scope: string; locale?: string }) {
  const [query, setQuery] = useState({ cursor: "", revision: 0 })
  const [state, setState] = useState<LoadState>({ kind: "loading" })
  const [marking, setMarking] = useState("")
  const [markFailed, setMarkFailed] = useState("")
  const write = useRef<AbortController | null>(null)

  useEffect(() => {
    if (!scope) return
    const read = new AbortController()
    void listMerchantNotifications(workspaceId, query.cursor, read.signal).then(page => {
      if (!read.signal.aborted) setState({ kind: "loaded", page })
    }).catch(error => {
      if (read.signal.aborted) return
      setState({ kind: creativeAccessLost(error) ? "denied" : "failed" })
      notifyCreativeSessionLoss(error)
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
      const { readAt } = await markMerchantNotificationRead(workspaceId, id, controller.signal)
      if (controller.signal.aborted) return
      setState(current => current.kind === "loaded" ? {
        kind: "loaded",
        page: { ...current.page, items: current.page.items.map(item => item.id === id ? { ...item, readAt } : item) },
      } : current)
    } catch (error) {
      if (controller.signal.aborted) return
      if (creativeAccessLost(error)) setState({ kind: "denied" })
      else setMarkFailed(id)
      notifyCreativeSessionLoss(error)
    } finally {
      if (write.current === controller) {
        write.current = null
        setMarking("")
      }
    }
  }

  const workspacePath = locale ? userWorkspacePath(locale, workspaceId) : `/w/${encodeURIComponent(workspaceId)}`
  const taskPath = locale ? `${workspacePath}/ai/runs` : ""
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <MerchantSidebar locale={locale} workspaceId={workspaceId} section="notifications" />
    <main className="w-full max-w-5xl space-y-6 p-6 lg:p-10">
      <h1 className="text-3xl font-semibold tracking-tight">站内通知</h1>
      {state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取通知…</p>}
      {state.kind === "denied" && <p role="alert" className="text-sm text-destructive">当前会话无法读取此空间的通知。 <a href={locale ? userAppPath(locale) : "/spaces"} className="underline">返回工作空间</a></p>}
      {state.kind === "failed" && <div className="space-y-3"><p role="alert" className="text-sm text-destructive">暂时无法读取通知。</p><Button variant="outline" onClick={() => load(query.cursor)}>重试</Button></div>}
      {state.kind === "loaded" && <>
        {state.page.items.length === 0 ? <p className="rounded-xl border p-5 text-sm text-muted-foreground">暂无通知</p> :
          <ul aria-label="站内通知" className="divide-y rounded-xl border bg-card">
            {state.page.items.map(item => <li key={item.id} className="flex flex-wrap items-center justify-between gap-4 p-4">
              <div className="min-w-0 space-y-1">
                <h2 className={item.readAt ? "font-medium" : "font-semibold"}>{notificationLabels[item.kind]}</h2>
                <p className="text-sm text-muted-foreground"><time dateTime={item.occurredAt}>{eventTime.format(new Date(item.occurredAt))}</time> · {item.readAt ? "已读" : "未读"}</p>
                {markFailed === item.id && <p role="alert" className="text-sm text-destructive">已读状态未确认，请重试。</p>}
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <a className="text-sm text-primary underline" href={locale ? taskPath : `${workspacePath}/projects/${encodeURIComponent(item.projectId)}/storyboard?videoTaskId=${encodeURIComponent(item.taskId)}`}>{locale ? "查看 AI 运行" : "查看原任务"}</a>
                {!item.readAt && <Button type="button" size="sm" variant="outline" disabled={!!marking} onClick={() => void markRead(item.id)}>{marking === item.id ? "正在标记…" : "标为已读"}</Button>}
              </div>
            </li>)}
          </ul>}
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={!!marking} onClick={() => load("")}>{query.cursor ? "返回最新通知" : "刷新"}</Button>
          {state.page.nextCursor && <Button variant="outline" disabled={!!marking} onClick={() => load(state.page.nextCursor ?? "")}>下一页</Button>}
        </div>
      </>}
    </main>
  </div>
}
