"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { adminConsoleAPI, permissionLabels, type AdminAccount, type AdminAccountDetail, type AdminAccountPage, type AdminPermission } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, permissionLabel, ReasonAction, useConsoleLoad, useStepUp } from "./console-kit"

const catalog = Object.keys(permissionLabels) as AdminPermission[]
const states: Record<string, { label: string; tone: "default" | "warning" | "muted" }> = { active: { label: "已启用", tone: "muted" }, pending: { label: "待激活", tone: "default" }, disabled: { label: "已停用", tone: "warning" } }
const actions: Record<string, string> = {
  admin_provision: "创建账号", admin_activate: "完成激活", admin_permissions_change: "调整权限", admin_disable: "停用账号", admin_restore: "恢复账号", admin_activation_resend: "重发激活邮件",
  merchant_user_disable: "停用商家用户", merchant_user_restore: "恢复商家用户", workspace_restrict: "限制空间", workspace_unrestrict: "解除空间限制",
}

function StatusBadge({ status }: { status: string }) {
  const state = states[status] ?? { label: status, tone: "muted" as const }
  return <Badge tone={state.tone}>{state.label}</Badge>
}

function PermissionPicker({ held, selected, onChange, disabled }: { held: readonly string[]; selected: readonly string[]; onChange: (next: AdminPermission[]) => void; disabled?: boolean }) {
  return (
    <fieldset className="grid gap-2 sm:grid-cols-2" disabled={disabled}>
      <legend className="mb-2 text-sm">权限（只能授予或移除自己持有的权限）</legend>
      {catalog.map(permission => {
        const allowed = held.includes(permission)
        return (
          <label key={permission} className={`flex items-center gap-2 text-sm ${allowed ? "" : "text-muted-foreground"}`} title={allowed ? undefined : "你未持有该权限，不能授予或移除"}>
            <input type="checkbox" checked={selected.includes(permission)} disabled={!allowed} onChange={event => onChange((event.target.checked ? [...selected, permission] : selected.filter(item => item !== permission)) as AdminPermission[])} />
            {permissionLabels[permission]}<span className="font-mono text-xs text-muted-foreground">{permission}</span>
          </label>
        )
      })}
    </fieldset>
  )
}

export function AdminsConsole() {
  const session = useAdminSession()
  const canManage = session.permissions.includes("admin.manage")
  const [selected, setSelected] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const list = useConsoleLoad<AdminAccountPage>(canManage ? signal => adminConsoleAPI.admins(null, signal) : null, String(canManage))
  const [more, setMore] = useState<{ items: AdminAccount[]; cursor: string | null; error: string }>({ items: [], cursor: null, error: "" })
  const { run, dialog } = useStepUp()
  if (!canManage) return <Forbidden permission="admin.manage" />
  const page = list.state.status === "ready" ? list.state.data : null
  const cursor = more.items.length ? more.cursor : page?.pageInfo.nextCursor ?? null
  const refresh = () => { list.reload(); setMore({ items: [], cursor: null, error: "" }) }
  async function loadMore() {
    if (!cursor) return
    try {
      const next = await adminConsoleAPI.admins(cursor)
      setMore(current => ({ items: [...current.items, ...next.items], cursor: next.pageInfo.nextCursor, error: "" }))
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error) })) }
  }
  return (
    <div className="space-y-6">
      {dialog}
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">admin 账号</h1>
          <p className="max-w-3xl text-sm leading-6 text-muted-foreground">创建后台账号、调整权限和停用账号。新账号通过激活邮件自行设置密码并绑定 MFA；系统始终保留至少一个可用的 admin 账号管理员，任何人都不能修改或停用自己。</p>
        </div>
        {!creating && <Button onClick={() => setCreating(true)}>新建 admin 账号</Button>}
      </header>
      {creating && <ProvisionForm held={session.permissions} run={run} onClose={() => setCreating(false)} onCreated={account => { setCreating(false); refresh(); setSelected(account.id) }} />}
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label="admin 账号列表" className="space-y-3">
          <LoadState state={list.state} permission="admin.manage" onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>暂无 admin 账号。</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.email}{item.id === session.userId && <span className="ml-2 text-xs text-muted-foreground">（当前账号）</span>}</span>
                        <span className="block truncate text-xs text-muted-foreground">{item.permissions.length ? item.permissions.map(permissionLabel).join("、") : "无权限"}</span>
                      </span>
                      <StatusBadge status={item.status} />
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>加载更多</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label="admin 账号详情">
          {selected ? <AdminDetail key={selected} id={selected} self={selected === session.userId} held={session.permissions} run={run} onChanged={refresh} /> : <Empty>选择左侧账号查看详情和操作记录。</Empty>}
        </section>
      </div>
    </div>
  )
}

type Run = <T>(action: () => Promise<T>) => Promise<T>

function ProvisionForm({ held, run, onClose, onCreated }: { held: readonly string[]; run: Run; onClose: () => void; onCreated: (account: AdminAccount) => void }) {
  const [permissions, setPermissions] = useState<AdminPermission[]>([])
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const data = new FormData(event.currentTarget)
    setPending(true); setError("")
    try {
      onCreated(await run(() => adminConsoleAPI.provision(String(data.get("email") ?? "").trim(), permissions, String(data.get("reason") ?? "").trim())))
    } catch (reason) {
      setError(reason instanceof AuthError && reason.code === "REAUTHENTICATION_REQUIRED" ? "未完成重新验证，账号未创建。" : errorMessage(reason))
    } finally { setPending(false) }
  }
  return (
    <form onSubmit={submit} className="max-w-2xl space-y-4 rounded-xl border p-5">
      <h2 className="text-lg font-semibold">新建 admin 账号</h2>
      <p className="text-sm leading-6 text-muted-foreground">账号创建后处于“待激活”状态，系统向该邮箱发送 24 小时内有效的激活链接；对方激活时自行设置密码并绑定 MFA，你不会看到任何密码或密钥。</p>
      <label className="grid gap-2 text-sm">邮箱<Input name="email" type="email" required maxLength={254} autoComplete="off" disabled={pending} /></label>
      <PermissionPicker held={held} selected={permissions} onChange={setPermissions} disabled={pending} />
      <label className="grid gap-2 text-sm">操作原因（必填，将写入审计）<Input name="reason" required maxLength={200} disabled={pending} placeholder="例如：新同事入职，负责商家支持" /></label>
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={pending}>{pending ? "创建中…" : "创建并发送激活邮件"}</Button>
        <Button type="button" variant="ghost" disabled={pending} onClick={onClose}>取消</Button>
      </div>
    </form>
  )
}

function AdminDetail({ id, self, held, run, onChanged }: { id: string; self: boolean; held: readonly string[]; run: Run; onChanged: () => void }) {
  const detail = useConsoleLoad<AdminAccountDetail>(signal => adminConsoleAPI.admin(id, signal), id)
  const [notice, setNotice] = useState("")
  const after = (message: string) => { setNotice(message); detail.reload(); onChanged() }
  return (
    <div className="space-y-5 rounded-xl border p-5">
      <LoadState state={detail.state} permission="admin.manage" onRetry={detail.reload}>{({ account, audit }) => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{account.email}</h2>
            <p className="font-mono text-xs text-muted-foreground">{account.id}</p>
          </div>
          <StatusBadge status={account.status} />
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label="创建时间">{formatTime(account.createdAt)}</Detail>
          <Detail label="最近登录">{formatTime(account.lastLoginAt)}</Detail>
          {account.status === "pending" && <Detail label="激活链接有效至（过期后请重发）">{account.activationExpiresAt ? formatTime(account.activationExpiresAt) : "无有效链接，请重发"}</Detail>}
        </dl>
        {notice && <p role="status" className="rounded-lg bg-muted p-3 text-sm">{notice}</p>}
        {self ? <p className="rounded-lg bg-muted p-3 text-sm">这是当前登录的账号。不能修改自己的权限或停用自己，请由其他 admin 账号管理员操作。</p> : <>
          <PermissionEditor key={account.permissions.join(",")} account={account} held={held} run={run} onSaved={() => after("权限已更新。")} />
          <div className="flex flex-wrap items-start gap-3">
            {account.status === "pending" && <ReasonAction optionalReason label="重发激活邮件" confirmLabel="确认重发" description="重发后此前发出的激活链接立即失效。" run={run} onSubmit={async () => { await adminConsoleAPI.resendActivation(id); after("激活邮件已重新发送，旧链接已失效。") }} />}
            {account.status === "disabled"
              ? <ReasonAction label="恢复账号" confirmLabel="确认恢复" description="恢复账号需要你持有该账号的全部权限；从未激活的账号恢复后仍需激活。" run={run} onSubmit={async reason => { await adminConsoleAPI.setAdminStatus(id, false, reason); after("账号已恢复。") }} />
              : <ReasonAction destructive label="停用账号" confirmLabel="确认停用" description="停用后该账号所有会话和未使用的邮件链接立即失效。" run={run} onSubmit={async reason => { await adminConsoleAPI.setAdminStatus(id, true, reason); after("账号已停用。") }} />}
          </div>
        </>}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">最近操作记录（最多 20 条）</h3>
          {audit.length ? (
            <ul className="divide-y rounded-lg border text-sm">{audit.map(entry => (
              <li key={entry.id} className="space-y-1 px-3 py-2">
                <p>{actions[entry.action] ?? entry.action}<span className="text-muted-foreground"> · {entry.actorEmail ?? "系统或命令行"} · {formatTime(entry.occurredAt)}</span></p>
                {entry.reason && <p className="text-xs text-muted-foreground">原因：{entry.reason}</p>}
                {entry.permissionsAfter && <p className="text-xs text-muted-foreground">权限：{(entry.permissionsBefore ?? []).map(permissionLabel).join("、") || "无"} → {entry.permissionsAfter.map(permissionLabel).join("、") || "无"}</p>}
              </li>
            ))}</ul>
          ) : <Empty>暂无操作记录。</Empty>}
        </div>
      </>}</LoadState>
    </div>
  )
}

function PermissionEditor({ account, held, run, onSaved }: { account: AdminAccount; held: readonly string[]; run: Run; onSaved: () => void }) {
  const [permissions, setPermissions] = useState(account.permissions as AdminPermission[])
  const changed = [...permissions].sort().join(",") !== [...account.permissions].sort().join(",")
  return (
    <div className="space-y-3 rounded-lg border p-4">
      <PermissionPicker held={held} selected={permissions} onChange={setPermissions} />
      {changed && <ReasonAction label="保存权限" confirmLabel="确认保存" description="权限变更立即生效并写入审计。" run={run} onSubmit={async reason => { await adminConsoleAPI.setPermissions(account.id, permissions, reason); onSaved() }} />}
    </div>
  )
}
