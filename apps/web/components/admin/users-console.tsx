"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type UserDetail, type UserPage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, SearchBar, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"

const roleLabel = (role: string, locale: string) => ({ owner: locale === "en-US" ? "Owner" : "所有者", admin: locale === "en-US" ? "Admin" : "管理员", member: locale === "en-US" ? "Member" : "成员" }[role] ?? role)
const invitationStateLabel = (state: string, locale: string) => ({ pending: locale === "en-US" ? "Pending" : "待接受", accepted: locale === "en-US" ? "Accepted" : "已接受", revoked: locale === "en-US" ? "Revoked" : "已撤销", expired: locale === "en-US" ? "Expired" : "已过期" }[state] ?? state)
const invitationKindLabel = (kind: string, locale: string) => ({ bootstrap: locale === "en-US" ? "Registration invitation" : "注册邀请", workspace: locale === "en-US" ? "Workspace invitation" : "空间邀请" }[kind] ?? kind)

export function UsersConsole() {
  const { locale, t, common } = useAdminCopy()
  const { permissions } = useAdminSession()
  const canRead = permissions.includes("user.read")
  const canManage = permissions.includes("user.manage")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad<UserPage>(canRead ? signal => adminConsoleAPI.users(query, null, signal) : null, `${canRead}:${query}`)
  const [more, setMore] = useState<{ items: UserPage["items"]; cursor: string | null; error: string }>({ items: [], cursor: null, error: "" })
  if (!canRead) return <Forbidden permission="user.read" />
  const page = list.state.status === "ready" ? list.state.data : null
  const cursor = more.items.length ? more.cursor : page?.pageInfo.nextCursor ?? null
  async function loadMore() {
    if (!cursor) return
    try {
      const next = await adminConsoleAPI.users(query, cursor)
      setMore(current => ({ items: [...current.items, ...next.items], cursor: next.pageInfo.nextCursor, error: "" }))
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error, locale) })) }
  }
  function search(value: string) { setQuery(value); setMore({ items: [], cursor: null, error: "" }); setSelected(null) }
  return (
    <div className="space-y-6">
      <header className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">{t("users.title")}</h1>
        <p className="max-w-3xl text-sm leading-6 text-muted-foreground">{t("users.description")}</p>
      </header>
      <SearchBar placeholder={t("users.searchPlaceholder")} initial={query} onSearch={search} hint={t("users.searchHint")} />
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label={t("users.listLabel")} className="space-y-3">
          <LoadState state={list.state} permission="user.read" onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>{query ? t("users.emptySearch") : t("users.empty")}</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.maskedEmail}</span>
                        <span className="block text-xs text-muted-foreground">{item.workspaceCount} {t("users.workspacesCount")} · {item.emailVerified ? t("users.verified") : t("users.unverified")} · {t("users.registeredAt")} {formatTime(item.createdAt, locale)}</span>
                      </span>
                      {item.status === "disabled" ? <Badge tone="warning">{t("users.disabled")}</Badge> : <Badge tone="muted">{t("users.normal")}</Badge>}
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>{common("loadMore")}</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label={t("users.detailLabel")}>
          {selected ? <UserDetail key={selected} id={selected} canManage={canManage} locale={locale} t={t} onChanged={() => { list.reload(); setMore({ items: [], cursor: null, error: "" }) }} /> : <Empty>{t("users.select")}</Empty>}
        </section>
      </div>
    </div>
  )
}

function UserDetail({ id, canManage, locale, t, onChanged }: { id: string; canManage: boolean; locale: string; t: (key: string, params?: Record<string, string | number | boolean | null | undefined>) => string; onChanged: () => void }) {
  const detail = useConsoleLoad<UserDetail>(signal => adminConsoleAPI.user(id, signal), id)
  const { run, dialog } = useStepUp()
  async function change(disabled: boolean, reason: string) {
    await adminConsoleAPI.setUserStatus(id, disabled, reason)
    detail.reload(); onChanged()
  }
  return (
    <div className="space-y-5 rounded-xl border p-5">
      {dialog}
      <LoadState state={detail.state} permission="user.read" onRetry={detail.reload}>{({ user, memberships, invitations, recentLogins }) => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{user.maskedEmail}</h2>
            <p className="font-mono text-xs text-muted-foreground">{user.id}</p>
          </div>
          {user.status === "disabled" ? <Badge tone="warning">{t("users.disabled")}</Badge> : <Badge tone="muted">{t("users.normal")}</Badge>}
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label={t("users.details.registeredAt")}>{formatTime(user.createdAt, locale)}</Detail>
          <Detail label={t("users.details.email")}>{user.emailVerified ? t("users.verified") : t("users.unverified")}</Detail>
          <Detail label={t("users.details.workspaces")}>{user.workspaceCount} {t("users.workspacesCount")}</Detail>
        </dl>
        {canManage && (user.status === "disabled"
          ? <ReasonAction label={t("users.restore")} confirmLabel={locale === "en-US" ? "Confirm restore" : "确认恢复"} description={locale === "en-US" ? "The user must sign in again after restoration." : "恢复后用户需要重新登录，原有会话不会恢复。"} run={run} onSubmit={reason => change(false, reason)} />
          : <ReasonAction destructive label={t("users.disable")} confirmLabel={locale === "en-US" ? "Confirm disable" : "确认停用"} description={locale === "en-US" ? "All sessions become invalid immediately. Workspace ownership does not change." : "停用后该用户所有会话立即失效；其空间、成员和内容保持不变，所有者身份不会转移。"} run={run} onSubmit={reason => change(true, reason)} />)}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("users.details.memberships")}</h3>
          {memberships.length ? (
            <ul className="divide-y rounded-lg border text-sm">{memberships.map(item => (
              <li key={item.workspaceId} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span>{item.workspaceName} · {roleLabel(item.role, locale)}</span>
                <span className="flex items-center gap-2 text-xs text-muted-foreground">{item.workspaceRestricted && <Badge tone="warning">{locale === "en-US" ? "Restricted" : "空间已限制"}</Badge>}{locale === "en-US" ? "Joined" : "加入于"} {formatTime(item.joinedAt, locale)}</span>
              </li>
            ))}</ul>
          ) : <Empty>{t("users.details.noMemberships")}</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("users.details.invitations")}</h3>
          {invitations.length ? (
            <ul className="divide-y rounded-lg border text-sm">{invitations.map(item => (
              <li key={item.id} className="space-y-1 px-3 py-2">
                <p>{invitationKindLabel(item.kind, locale)}{item.workspaceName ? ` · ${item.workspaceName}` : ""} · {roleLabel(item.role, locale)} · {invitationStateLabel(item.status, locale)}</p>
                <p className="text-xs text-muted-foreground">{locale === "en-US" ? "Sent" : "发出于"} {formatTime(item.createdAt, locale)} · {locale === "en-US" ? "Expires" : "有效至"} {formatTime(item.expiresAt, locale)}{item.deliveryFailed ? (locale === "en-US" ? " · Delivery failed" : " · 邮件发送失败") : item.deliveredAt ? ` · ${locale === "en-US" ? "Delivered" : "已送达"} ${formatTime(item.deliveredAt, locale)}` : ""}</p>
              </li>
            ))}</ul>
          ) : <Empty>{t("users.details.noInvitations")}</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("users.details.logins")}</h3>
          {recentLogins.length ? <ul className="grid gap-1 text-sm sm:grid-cols-2">{recentLogins.map((time, index) => <li key={`${time}-${index}`}>{formatTime(time, locale)}</li>)}</ul> : <Empty>{t("users.details.noLogins")}</Empty>}
        </div>
      </>}</LoadState>
    </div>
  )
}
