"use client"
import { useState } from "react"
import { accountEnumLabel } from "@/lib/admin-account-messages"
import { formatNumber } from "@/lib/format"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type UserDetail, type UserPage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, SearchBar, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"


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
                        <span className="block text-xs text-muted-foreground">{formatNumber(item.workspaceCount, locale)} {item.workspaceCount === 1 ? t("accounts.workspaceSingular") : t("users.workspacesCount")} · {item.emailVerified ? t("users.verified") : t("users.unverified")} · {t("users.registeredAt")} {formatTime(item.createdAt, locale)}</span>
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
          <Detail label={t("users.details.workspaces")}>{formatNumber(user.workspaceCount, locale)} {user.workspaceCount === 1 ? t("accounts.workspaceSingular") : t("users.workspacesCount")}</Detail>
        </dl>
        {canManage && (user.status === "disabled"
          ? <ReasonAction label={t("users.restore")} confirmLabel={t("accounts.confirmRestore")} description={t("users.restoreDescription")} run={run} onSubmit={reason => change(false, reason)} />
          : <ReasonAction destructive label={t("users.disable")} confirmLabel={t("accounts.confirmDisable")} description={t("users.disableDescription")} run={run} onSubmit={reason => change(true, reason)} />)}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("users.details.memberships")}</h3>
          {memberships.length ? (
            <ul className="divide-y rounded-lg border text-sm">{memberships.map(item => (
              <li key={item.workspaceId} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span>{item.workspaceName} · {accountEnumLabel("role", item.role, t)}</span>
                <span className="flex items-center gap-2 text-xs text-muted-foreground">{item.workspaceRestricted && <Badge tone="warning">{t("users.restricted")}</Badge>}{t("users.joined")} {formatTime(item.joinedAt, locale)}</span>
              </li>
            ))}</ul>
          ) : <Empty>{t("users.details.noMemberships")}</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("users.details.invitations")}</h3>
          {invitations.length ? (
            <ul className="divide-y rounded-lg border text-sm">{invitations.map(item => (
              <li key={item.id} className="space-y-1 px-3 py-2">
                <p>{accountEnumLabel("invitationKind", item.kind, t)}{item.workspaceName ? ` · ${item.workspaceName}` : ""} · {accountEnumLabel("role", item.role, t)} · {accountEnumLabel("invitationStatus", item.status, t)}</p>
                <p className="text-xs text-muted-foreground">{t("users.sent")} {formatTime(item.createdAt, locale)} · {t("users.expires")} {formatTime(item.expiresAt, locale)}{item.deliveryFailed ? t("users.deliveryFailed") : item.deliveredAt ? ` · ${t("users.delivered")} ${formatTime(item.deliveredAt, locale)}` : ""}</p>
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
