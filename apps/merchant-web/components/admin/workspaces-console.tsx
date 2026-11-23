"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminWorkspaceDetail, type AdminWorkspacePage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { WorkspaceTasks } from "./workspace-tasks"
import { WorkspaceTicketList } from "./tickets-console"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, SearchBar, useConsoleLoad, useStepUp } from "./console-kit"

const roles: Record<string, string> = { owner: "所有者", admin: "管理员", member: "成员" }
const kinds: Record<string, string> = {
  grant: "入账",
  adjustment_debit: "人工扣减",
  generation_reserve: "生成预占",
  generation_release: "释放生成预占",
  generation_settle: "生成结算",
  generation_refund: "消耗退回",
  refund_reserve: "退款冻结",
  refund_release: "释放退款冻结",
  refund_commit: "退款扣除",
}

export function WorkspacesConsole() {
  const { permissions } = useAdminSession()
  const canRead = permissions.includes("merchant.read")
  const canManage = permissions.includes("merchant.manage")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad<AdminWorkspacePage>(canRead ? signal => adminConsoleAPI.workspaces(query, null, signal) : null, `${canRead}:${query}`)
  const [more, setMore] = useState<{ items: AdminWorkspacePage["items"]; cursor: string | null; error: string }>({ items: [], cursor: null, error: "" })
  if (!canRead) return <Forbidden permission="merchant.read" />
  const page = list.state.status === "ready" ? list.state.data : null
  const cursor = more.items.length ? more.cursor : page?.pageInfo.nextCursor ?? null
  async function loadMore() {
    if (!cursor) return
    try {
      const next = await adminConsoleAPI.workspaces(query, cursor)
      setMore(current => ({ items: [...current.items, ...next.items], cursor: next.pageInfo.nextCursor, error: "" }))
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error) })) }
  }
  function search(value: string) { setQuery(value); setMore({ items: [], cursor: null, error: "" }); setSelected(null) }
  return (
    <div className="space-y-6">
      <header className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">商家空间</h1>
        <p className="max-w-3xl text-sm leading-6 text-muted-foreground">查询商家工作空间的成员、余额和近 30 天用量。限制空间会阻止新建上传等付费或生成入口，已有内容仍可查看和导出；后台不能修改商家素材或确认报价。</p>
      </header>
      <SearchBar placeholder="空间名称或完整空间 ID" initial={query} onSearch={search} hint="名称支持包含匹配；输入完整 ID 时精确查询。" />
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label="空间列表" className="space-y-3">
          <LoadState state={list.state} permission="merchant.read" onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>{query ? "没有符合条件的空间。" : "暂无商家空间。"}</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.name}</span>
                        <span className="block text-xs text-muted-foreground">{item.memberCount} 名成员 · 创建于 {formatTime(item.createdAt)}</span>
                      </span>
                      {item.restricted ? <Badge tone="warning">已限制</Badge> : <Badge tone="muted">正常</Badge>}
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>加载更多</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label="空间详情">
          {selected ? <WorkspaceDetail key={selected} id={selected} canManage={canManage} onChanged={() => { list.reload(); setMore({ items: [], cursor: null, error: "" }) }} /> : <Empty>选择左侧空间查看详情。</Empty>}
        </section>
      </div>
    </div>
  )
}

function WorkspaceDetail({ id, canManage, onChanged }: { id: string; canManage: boolean; onChanged: () => void }) {
  const { permissions } = useAdminSession()
  const detail = useConsoleLoad<AdminWorkspaceDetail>(signal => adminConsoleAPI.workspace(id, signal), id)
  const orders = useConsoleLoad(permissions.includes("payment.read") ? signal => adminConsoleAPI.workspacePaymentOrders(id, signal) : null, `payment-orders:${id}:${permissions.includes("payment.read")}`)
  const { run, dialog } = useStepUp()
  return (
    <div className="space-y-5 rounded-xl border p-5">
      {dialog}
      <LoadState state={detail.state} permission="merchant.read" onRetry={detail.reload}>{workspace => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{workspace.name}</h2>
            <p className="font-mono text-xs text-muted-foreground">{workspace.id}</p>
          </div>
          {workspace.restriction ? <Badge tone="warning">已限制</Badge> : <Badge tone="muted">正常</Badge>}
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label="创建时间">{formatTime(workspace.createdAt)}</Detail>
          <Detail label="成员数">{workspace.memberCount}</Detail>
          <Detail label="可用点数">{workspace.wallet.available}</Detail>
          <Detail label="生成预占">{workspace.wallet.reserved}</Detail>
          <Detail label="退款冻结">{workspace.wallet.refundReserved}</Detail>
        </dl>
        {workspace.restriction && (
          <div role="status" className="space-y-1 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-sm">
            <p className="font-medium text-destructive">空间已限制，新建上传等付费或生成入口不可用。</p>
            <p>原因：{workspace.restriction.reason}</p>
            <p className="text-xs text-muted-foreground">由 {workspace.restriction.restrictedBy} 于 {formatTime(workspace.restriction.restrictedAt)} 设置</p>
          </div>
        )}
        {canManage && (workspace.restriction
          ? <ReasonAction label="解除限制" confirmLabel="确认解除" description="解除后商家可恢复新建上传等操作。" run={run} onSubmit={async reason => { detail.replace(await adminConsoleAPI.restrictWorkspace(id, false, reason)); onChanged() }} />
          : <ReasonAction destructive label="限制空间" confirmLabel="确认限制" description="限制后该空间不能新建上传等付费或生成操作，已有内容、成员和余额保持不变。" run={run} onSubmit={async reason => { detail.replace(await adminConsoleAPI.restrictWorkspace(id, true, reason)); onChanged() }} />)}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">成员</h3>
          {workspace.members.length ? (
            <table className="w-full text-sm">
              <thead className="text-left text-xs text-muted-foreground"><tr><th className="py-1 font-normal">邮箱（脱敏）</th><th className="font-normal">角色</th><th className="font-normal">账号状态</th><th className="font-normal">加入时间</th></tr></thead>
              <tbody className="divide-y">{workspace.members.map(member => (
                <tr key={member.userId}><td className="py-2">{member.maskedEmail}</td><td>{roles[member.role] ?? member.role}</td><td>{member.status === "disabled" ? <Badge tone="warning">已停用</Badge> : "正常"}</td><td>{formatTime(member.joinedAt)}</td></tr>
              ))}</tbody>
            </table>
          ) : <Empty>该空间暂无成员。</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">近 30 天点数流水（自 {formatTime(workspace.usageSince)}）</h3>
          {workspace.usage.length ? (
            <ul className="grid gap-2 sm:grid-cols-2">{workspace.usage.map(item => (
              <li key={item.kind} className="rounded-lg bg-muted/50 px-3 py-2 text-sm">{kinds[item.kind] ?? item.kind}：{item.amount} 点（{item.entries} 笔）</li>
            ))}</ul>
          ) : <Empty>近 30 天没有点数流水。</Empty>}
        </div>
        {permissions.includes("payment.read") && <div className="space-y-2"><h3 className="text-sm font-semibold">关联支付订单</h3><LoadState state={orders.state} permission="payment.read" onRetry={orders.reload}>{data => data.items.length ? <ul className="grid gap-2 sm:grid-cols-2">{data.items.map(order => <li key={order.id} className="rounded-lg bg-muted/50 px-3 py-2 text-sm"><a className="font-medium text-primary underline" href={`/admin/orders?orderId=${encodeURIComponent(order.id)}`}>{order.id}</a><span className="ml-2">{order.status} · {order.price.amountMinor} {order.price.currency}</span></li>)}</ul> : <Empty>该空间暂无支付订单。</Empty>}</LoadState></div>}
        {permissions.includes("video_task.read")
          ? <WorkspaceTasks key={id} workspaceId={id} canManageInput={permissions.includes("task_input.manage")} canRecover={canManage} />
          : <div className="space-y-2"><h3 className="text-sm font-semibold">关联任务</h3><p className="text-sm text-muted-foreground">未授权查看任务，需要“视频任务查看”权限。</p></div>}
        {permissions.includes("ops_ticket.read") && <WorkspaceTicketList workspaceId={id} />}
      </>}</LoadState>
    </div>
  )
}
