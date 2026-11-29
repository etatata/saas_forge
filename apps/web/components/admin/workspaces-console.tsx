"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminWorkspaceDetail, type AdminWorkspacePage } from "../../../../packages/api-client/src/admin-console"
import { adminLocalePath } from "@/lib/admin-locale"
import { useAdminSession } from "./admin-boundary"
import { WorkspaceTicketList } from "./tickets-console"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, SearchBar, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"

const roleLabel = (role: string, locale: string) => ({ owner: locale === "en-US" ? "Owner" : "所有者", admin: locale === "en-US" ? "Admin" : "管理员", member: locale === "en-US" ? "Member" : "成员" }[role] ?? role)
const kindLabel = (kind: string, locale: string) => ({ grant: locale === "en-US" ? "Grant" : "入账", adjustment_debit: locale === "en-US" ? "Manual debit" : "人工扣减", generation_reserve: locale === "en-US" ? "Generation reserve" : "生成预占", generation_release: locale === "en-US" ? "Generation release" : "释放生成预占", generation_settle: locale === "en-US" ? "Generation settlement" : "生成结算", generation_refund: locale === "en-US" ? "Generation refund" : "消耗退回", refund_reserve: locale === "en-US" ? "Refund reserve" : "退款冻结", refund_release: locale === "en-US" ? "Refund release" : "释放退款冻结", refund_commit: locale === "en-US" ? "Refund debit" : "退款扣除" }[kind] ?? kind)

export function WorkspacesConsole() {
  const { locale, t, common } = useAdminCopy()
  const { permissions } = useAdminSession()
  const canRead = permissions.includes("user.read")
  const canManage = permissions.includes("user.manage")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad<AdminWorkspacePage>(canRead ? signal => adminConsoleAPI.workspaces(query, null, signal) : null, `${canRead}:${query}`)
  const [more, setMore] = useState<{ items: AdminWorkspacePage["items"]; cursor: string | null; error: string }>({ items: [], cursor: null, error: "" })
  if (!canRead) return <Forbidden permission="user.read" />
  const page = list.state.status === "ready" ? list.state.data : null
  const cursor = more.items.length ? more.cursor : page?.pageInfo.nextCursor ?? null
  async function loadMore() {
    if (!cursor) return
    try {
      const next = await adminConsoleAPI.workspaces(query, cursor)
      setMore(current => ({ items: [...current.items, ...next.items], cursor: next.pageInfo.nextCursor, error: "" }))
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error, locale) })) }
  }
  function search(value: string) { setQuery(value); setMore({ items: [], cursor: null, error: "" }); setSelected(null) }
  return (
    <div className="space-y-6">
      <header className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">{t("workspaces.title")}</h1>
        <p className="max-w-3xl text-sm leading-6 text-muted-foreground">{t("workspaces.description")}</p>
      </header>
      <SearchBar placeholder={t("workspaces.searchPlaceholder")} initial={query} onSearch={search} hint={t("workspaces.searchHint")} />
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label={t("workspaces.listLabel")} className="space-y-3">
          <LoadState state={list.state} permission="user.read" onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>{query ? t("workspaces.emptySearch") : t("workspaces.empty")}</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.name}</span>
                        <span className="block text-xs text-muted-foreground">{item.memberCount} {locale === "en-US" ? "members" : "名成员"} · {locale === "en-US" ? "Created" : "创建于"} {formatTime(item.createdAt, locale)}</span>
                      </span>
                      {item.restricted ? <Badge tone="warning">{t("workspaces.restricted")}</Badge> : <Badge tone="muted">{t("workspaces.normal")}</Badge>}
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>{common("loadMore")}</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label={t("workspaces.detailLabel")}>
          {selected ? <WorkspaceDetail key={selected} id={selected} canManage={canManage} locale={locale} t={t} onChanged={() => { list.reload(); setMore({ items: [], cursor: null, error: "" }) }} /> : <Empty>{t("workspaces.select")}</Empty>}
        </section>
      </div>
    </div>
  )
}

function WorkspaceDetail({ id, canManage, locale, t, onChanged }: { id: string; canManage: boolean; locale: string; t: (key: string, params?: Record<string, string | number | boolean | null | undefined>) => string; onChanged: () => void }) {
  const { permissions } = useAdminSession()
  const detail = useConsoleLoad<AdminWorkspaceDetail>(signal => adminConsoleAPI.workspace(id, signal), id)
  const orders = useConsoleLoad(permissions.includes("payment.read") ? signal => adminConsoleAPI.workspacePaymentOrders(id, signal) : null, `payment-orders:${id}:${permissions.includes("payment.read")}`)
  const { run, dialog } = useStepUp()
  return (
    <div className="space-y-5 rounded-xl border p-5">
      {dialog}
      <LoadState state={detail.state} permission="user.read" onRetry={detail.reload}>{workspace => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{workspace.name}</h2>
            <p className="font-mono text-xs text-muted-foreground">{workspace.id}</p>
          </div>
          {workspace.restriction ? <Badge tone="warning">{t("workspaces.restricted")}</Badge> : <Badge tone="muted">{t("workspaces.normal")}</Badge>}
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label={locale === "en-US" ? "Created" : "创建时间"}>{formatTime(workspace.createdAt, locale)}</Detail>
          <Detail label={locale === "en-US" ? "Members" : "成员数"}>{workspace.memberCount}</Detail>
          <Detail label={locale === "en-US" ? "Available credits" : "可用点数"}>{workspace.wallet.available}</Detail>
          <Detail label={locale === "en-US" ? "Generation reserve" : "生成预占"}>{workspace.wallet.reserved}</Detail>
          <Detail label={locale === "en-US" ? "Refund reserve" : "退款冻结"}>{workspace.wallet.refundReserved}</Detail>
        </dl>
        {workspace.restriction && (
          <div role="status" className="space-y-1 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-sm">
            <p className="font-medium text-destructive">{locale === "en-US" ? "This workspace is restricted. New paid or generated operations are unavailable." : "空间已限制，新建上传等付费或生成入口不可用。"}</p>
            <p>{locale === "en-US" ? "Reason" : "原因"}：{workspace.restriction.reason}</p>
            <p className="text-xs text-muted-foreground">{locale === "en-US" ? "Set by" : "由"} {workspace.restriction.restrictedBy} {locale === "en-US" ? "at" : "于"} {formatTime(workspace.restriction.restrictedAt, locale)}</p>
          </div>
        )}
        {canManage && (workspace.restriction
          ? <ReasonAction label={t("workspaces.unrestrict")} confirmLabel={locale === "en-US" ? "Confirm" : "确认解除"} description={locale === "en-US" ? "Users can start new operations again after removal." : "解除后用户可恢复新建上传等操作。"} run={run} onSubmit={async reason => { detail.replace(await adminConsoleAPI.restrictWorkspace(id, false, reason)); onChanged() }} />
          : <ReasonAction destructive label={t("workspaces.restrict")} confirmLabel={locale === "en-US" ? "Confirm" : "确认限制"} description={locale === "en-US" ? "New paid or generated operations will be blocked." : "限制后该空间不能新建上传等付费或生成操作，已有内容、成员和余额保持不变。"} run={run} onSubmit={async reason => { detail.replace(await adminConsoleAPI.restrictWorkspace(id, true, reason)); onChanged() }} />)}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("workspaces.members")}</h3>
          {workspace.members.length ? (
            <table className="w-full text-sm">
              <thead className="text-left text-xs text-muted-foreground"><tr><th className="py-1 font-normal">邮箱（脱敏）</th><th className="font-normal">角色</th><th className="font-normal">账号状态</th><th className="font-normal">加入时间</th></tr></thead>
              <tbody className="divide-y">{workspace.members.map(member => (
                <tr key={member.userId}><td className="py-2">{member.maskedEmail}</td><td>{roleLabel(member.role, locale)}</td><td>{member.status === "disabled" ? <Badge tone="warning">{locale === "en-US" ? "Disabled" : "已停用"}</Badge> : t("workspaces.normal")}</td><td>{formatTime(member.joinedAt, locale)}</td></tr>
              ))}</tbody>
            </table>
          ) : <Empty>{t("workspaces.noMembers")}</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("workspaces.usage", { date: formatTime(workspace.usageSince, locale) })}</h3>
          {workspace.usage.length ? (
            <ul className="grid gap-2 sm:grid-cols-2">{workspace.usage.map(item => (
              <li key={item.kind} className="rounded-lg bg-muted/50 px-3 py-2 text-sm">{kindLabel(item.kind, locale)}: {item.amount} {locale === "en-US" ? "credits" : "点"} ({item.entries} {locale === "en-US" ? "entries" : "笔"})</li>
            ))}</ul>
          ) : <Empty>{t("workspaces.noUsage")}</Empty>}
        </div>
        {permissions.includes("payment.read") && <div className="space-y-2"><h3 className="text-sm font-semibold">{t("workspaces.paymentOrders")}</h3><LoadState state={orders.state} permission="payment.read" onRetry={orders.reload}>{data => data.items.length ? <ul className="grid gap-2 sm:grid-cols-2">{data.items.map(order => <li key={order.id} className="rounded-lg bg-muted/50 px-3 py-2 text-sm"><a className="font-medium text-primary underline" href={`${adminLocalePath(locale, "orders")}?orderId=${encodeURIComponent(order.id)}`}>{order.id}</a><span className="ml-2">{order.status} · {order.price.amountMinor} {order.price.currency}</span></li>)}</ul> : <Empty>{t("workspaces.noPaymentOrders")}</Empty>}</LoadState></div>}
        {permissions.includes("ops_ticket.read") && <WorkspaceTicketList workspaceId={id} />}
      </>}</LoadState>
    </div>
  )
}
