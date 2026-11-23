"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type MerchantUserDetail, type MerchantUserPage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, SearchBar, useConsoleLoad, useStepUp } from "./console-kit"

const roles: Record<string, string> = { owner: "所有者", admin: "管理员", member: "成员" }
const invitationStates: Record<string, string> = { pending: "待接受", accepted: "已接受", revoked: "已撤销", expired: "已过期" }
const invitationKinds: Record<string, string> = { bootstrap: "注册邀请", workspace: "空间邀请" }

export function UsersConsole() {
  const { permissions } = useAdminSession()
  const canRead = permissions.includes("merchant.read")
  const canManage = permissions.includes("merchant.manage")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad<MerchantUserPage>(canRead ? signal => adminConsoleAPI.merchantUsers(query, null, signal) : null, `${canRead}:${query}`)
  const [more, setMore] = useState<{ items: MerchantUserPage["items"]; cursor: string | null; error: string }>({ items: [], cursor: null, error: "" })
  if (!canRead) return <Forbidden permission="merchant.read" />
  const page = list.state.status === "ready" ? list.state.data : null
  const cursor = more.items.length ? more.cursor : page?.pageInfo.nextCursor ?? null
  async function loadMore() {
    if (!cursor) return
    try {
      const next = await adminConsoleAPI.merchantUsers(query, cursor)
      setMore(current => ({ items: [...current.items, ...next.items], cursor: next.pageInfo.nextCursor, error: "" }))
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error) })) }
  }
  function search(value: string) { setQuery(value); setMore({ items: [], cursor: null, error: "" }); setSelected(null) }
  return (
    <div className="space-y-6">
      <header className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">用户账号</h1>
        <p className="max-w-3xl text-sm leading-6 text-muted-foreground">查询商家用户的空间成员关系、邀请记录和最近登录。邮箱始终脱敏显示；停用后该用户下一次请求即失效，空间及其他成员不受影响，不提供所有权转移。</p>
      </header>
      <SearchBar placeholder="完整邮箱或用户 ID" initial={query} onSearch={search} hint="仅支持完整邮箱或完整用户 ID 精确查询，不支持模糊匹配。" />
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label="用户列表" className="space-y-3">
          <LoadState state={list.state} permission="merchant.read" onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>{query ? "没有找到该用户，请确认输入的是完整邮箱或用户 ID。" : "暂无商家用户。"}</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.maskedEmail}</span>
                        <span className="block text-xs text-muted-foreground">{item.workspaceCount} 个空间 · {item.emailVerified ? "邮箱已验证" : "邮箱未验证"} · 注册于 {formatTime(item.createdAt)}</span>
                      </span>
                      {item.status === "disabled" ? <Badge tone="warning">已停用</Badge> : <Badge tone="muted">正常</Badge>}
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>加载更多</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label="用户详情">
          {selected ? <UserDetail key={selected} id={selected} canManage={canManage} onChanged={() => { list.reload(); setMore({ items: [], cursor: null, error: "" }) }} /> : <Empty>选择左侧用户查看详情。</Empty>}
        </section>
      </div>
    </div>
  )
}

function UserDetail({ id, canManage, onChanged }: { id: string; canManage: boolean; onChanged: () => void }) {
  const detail = useConsoleLoad<MerchantUserDetail>(signal => adminConsoleAPI.merchantUser(id, signal), id)
  const { run, dialog } = useStepUp()
  async function change(disabled: boolean, reason: string) {
    await adminConsoleAPI.setMerchantUserStatus(id, disabled, reason)
    detail.reload(); onChanged()
  }
  return (
    <div className="space-y-5 rounded-xl border p-5">
      {dialog}
      <LoadState state={detail.state} permission="merchant.read" onRetry={detail.reload}>{({ user, memberships, invitations, recentLogins }) => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{user.maskedEmail}</h2>
            <p className="font-mono text-xs text-muted-foreground">{user.id}</p>
          </div>
          {user.status === "disabled" ? <Badge tone="warning">已停用</Badge> : <Badge tone="muted">正常</Badge>}
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label="注册时间">{formatTime(user.createdAt)}</Detail>
          <Detail label="邮箱验证">{user.emailVerified ? "已验证" : "未验证"}</Detail>
          <Detail label="所属空间">{user.workspaceCount} 个</Detail>
        </dl>
        {canManage && (user.status === "disabled"
          ? <ReasonAction label="恢复账号" confirmLabel="确认恢复" description="恢复后用户需要重新登录，原有会话不会恢复。" run={run} onSubmit={reason => change(false, reason)} />
          : <ReasonAction destructive label="停用账号" confirmLabel="确认停用" description="停用后该用户所有会话立即失效；其空间、成员和内容保持不变，所有者身份不会转移。" run={run} onSubmit={reason => change(true, reason)} />)}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">空间成员关系</h3>
          {memberships.length ? (
            <ul className="divide-y rounded-lg border text-sm">{memberships.map(item => (
              <li key={item.workspaceId} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span>{item.workspaceName} · {roles[item.role] ?? item.role}</span>
                <span className="flex items-center gap-2 text-xs text-muted-foreground">{item.workspaceRestricted && <Badge tone="warning">空间已限制</Badge>}加入于 {formatTime(item.joinedAt)}</span>
              </li>
            ))}</ul>
          ) : <Empty>没有空间成员关系。</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">邀请记录</h3>
          {invitations.length ? (
            <ul className="divide-y rounded-lg border text-sm">{invitations.map(item => (
              <li key={item.id} className="space-y-1 px-3 py-2">
                <p>{invitationKinds[item.kind] ?? item.kind}{item.workspaceName ? ` · ${item.workspaceName}` : ""} · {roles[item.role] ?? item.role} · {invitationStates[item.status] ?? item.status}</p>
                <p className="text-xs text-muted-foreground">发出于 {formatTime(item.createdAt)} · 有效至 {formatTime(item.expiresAt)}{item.deliveryFailed ? " · 邮件发送失败" : item.deliveredAt ? ` · 已送达 ${formatTime(item.deliveredAt)}` : ""}</p>
              </li>
            ))}</ul>
          ) : <Empty>没有邀请记录。</Empty>}
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">最近登录（最多 20 次）</h3>
          {recentLogins.length ? <ul className="grid gap-1 text-sm sm:grid-cols-2">{recentLogins.map((time, index) => <li key={`${time}-${index}`}>{formatTime(time)}</li>)}</ul> : <Empty>暂无登录记录。</Empty>}
        </div>
      </>}</LoadState>
    </div>
  )
}
