"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { adminConsoleAPI, permissionLabels, type AdminAccount, type AdminAccountDetail, type AdminAccountPage, type AdminPermission } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Badge, Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, permissionLabel, ReasonAction, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"

const catalog = Object.keys(permissionLabels) as AdminPermission[]
const states: Record<string, { tone: "default" | "warning" | "muted" }> = { active: { tone: "muted" }, pending: { tone: "default" }, disabled: { tone: "warning" } }
const actionLabels: Record<string, { zh: string; en: string }> = {
  admin_provision: { zh: "创建账号", en: "Create account" }, admin_activate: { zh: "完成激活", en: "Complete activation" }, admin_permissions_change: { zh: "调整权限", en: "Change permissions" }, admin_disable: { zh: "停用账号", en: "Disable account" }, admin_restore: { zh: "恢复账号", en: "Restore account" }, admin_activation_resend: { zh: "重发激活邮件", en: "Resend activation email" },
  user_disable: { zh: "停用用户", en: "Disable user" }, user_restore: { zh: "恢复用户", en: "Restore user" }, workspace_restrict: { zh: "限制空间", en: "Restrict workspace" }, workspace_unrestrict: { zh: "解除空间限制", en: "Remove workspace restriction" },
}

type Translate = (key: string, params?: Record<string, string | number | boolean | null | undefined>) => string

function StatusBadge({ status, locale, label }: { status: string; locale?: string; label?: string }) {
  const state = states[status] ?? { tone: "muted" as const }
  const labels = locale === "en-US" ? { active: "Active", pending: "Pending activation", disabled: "Disabled" } : { active: "已启用", pending: "待激活", disabled: "已停用" }
  return <Badge tone={state.tone}>{label ?? labels[status as keyof typeof labels] ?? status}</Badge>
}

function PermissionPicker({ held, selected, onChange, disabled, locale, legend, unavailable }: { held: readonly string[]; selected: readonly string[]; onChange: (next: AdminPermission[]) => void; disabled?: boolean; locale?: string; legend?: string; unavailable?: string }) {
  return (
    <fieldset className="grid gap-2 sm:grid-cols-2" disabled={disabled}>
      <legend className="mb-2 text-sm">{legend ?? (locale === "en-US" ? "Permissions (you may change only permissions you hold)" : "权限（只能授予或移除自己持有的权限）")}</legend>
      {catalog.map(permission => {
        const allowed = held.includes(permission)
        return (
          <label key={permission} className={`flex items-center gap-2 text-sm ${allowed ? "" : "text-muted-foreground"}`} title={allowed ? undefined : unavailable ?? (locale === "en-US" ? "You do not hold this permission" : "你未持有该权限，不能授予或移除")}>
            <input type="checkbox" checked={selected.includes(permission)} disabled={!allowed} onChange={event => onChange((event.target.checked ? [...selected, permission] : selected.filter(item => item !== permission)) as AdminPermission[])} />
            {permissionLabel(permission, locale)}<span className="font-mono text-xs text-muted-foreground">{permission}</span>
          </label>
        )
      })}
    </fieldset>
  )
}

export function AdminsConsole() {
  const { locale, t, common } = useAdminCopy()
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
    } catch (error) { setMore(current => ({ ...current, error: errorMessage(error, locale) })) }
  }
  return (
    <div className="space-y-6">
      {dialog}
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">{t("admins.title")}</h1>
          <p className="max-w-3xl text-sm leading-6 text-muted-foreground">{t("admins.description")}</p>
        </div>
        {!creating && <Button onClick={() => setCreating(true)}>{t("admins.create")}</Button>}
      </header>
      {creating && <ProvisionForm held={session.permissions} run={run} locale={locale} t={t} onClose={() => setCreating(false)} onCreated={account => { setCreating(false); refresh(); setSelected(account.id) }} />}
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-label={t("admins.listLabel")} className="space-y-3">
          <LoadState state={list.state} permission="admin.manage" locale={locale} onRetry={list.reload}>{data => {
            const items = [...data.items, ...more.items]
            if (!items.length) return <Empty>{t("admins.empty")}</Empty>
            return <>
              <ul className="divide-y rounded-xl border">
                {items.map(item => (
                  <li key={item.id}>
                    <button type="button" onClick={() => setSelected(item.id)} aria-current={selected === item.id ? "true" : undefined} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
                      <span className="min-w-0 space-y-1">
                        <span className="block truncate font-medium">{item.email}{item.id === session.userId && <span className="ml-2 text-xs text-muted-foreground">{t("admins.current")}</span>}</span>
                        <span className="block truncate text-xs text-muted-foreground">{item.permissions.length ? item.permissions.map(permission => permissionLabel(permission, locale)).join(locale === "en-US" ? ", " : "、") : t("admins.noPermission")}</span>
                      </span>
                      <StatusBadge status={item.status} locale={locale} />
                    </button>
                  </li>
                ))}
              </ul>
              {more.error && <p role="alert" className="text-sm text-destructive">{more.error}</p>}
              {cursor && <Button variant="outline" onClick={() => void loadMore()}>{common("loadMore")}</Button>}
            </>
          }}</LoadState>
        </section>
        <section aria-label={t("admins.detailLabel")}>
          {selected ? <AdminDetail key={selected} id={selected} self={selected === session.userId} held={session.permissions} locale={locale} t={t} run={run} onChanged={refresh} /> : <Empty>{t("admins.select")}</Empty>}
        </section>
      </div>
    </div>
  )
}

type Run = <T>(action: () => Promise<T>) => Promise<T>

function ProvisionForm({ held, run, locale = "zh-CN", t, onClose, onCreated }: { held: readonly string[]; run: Run; locale?: string; t: Translate; onClose: () => void; onCreated: (account: AdminAccount) => void }) {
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
      setError(reason instanceof AuthError && reason.code === "REAUTHENTICATION_REQUIRED" ? (locale === "en-US" ? "Reauthentication was not completed. The account was not created." : "未完成重新验证，账号未创建。") : errorMessage(reason, locale))
    } finally { setPending(false) }
  }
  return (
    <form onSubmit={submit} className="max-w-2xl space-y-4 rounded-xl border p-5">
      <h2 className="text-lg font-semibold">{t("admins.newTitle")}</h2>
      <p className="text-sm leading-6 text-muted-foreground">{t("admins.newDescription")}</p>
      <label className="grid gap-2 text-sm">{t("admins.email")}<Input name="email" type="email" required maxLength={254} autoComplete="off" disabled={pending} /></label>
      <PermissionPicker held={held} selected={permissions} onChange={setPermissions} disabled={pending} locale={locale} legend={t("admins.permissionLegend")} unavailable={t("admins.permissionUnavailable")} />
      <label className="grid gap-2 text-sm">{t("admins.reason")}<Input name="reason" required maxLength={200} disabled={pending} /></label>
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={pending}>{pending ? (locale === "en-US" ? "Creating…" : "创建中…") : t("admins.createAndSend")}</Button>
        <Button type="button" variant="ghost" disabled={pending} onClick={onClose}>{t("admins.cancel")}</Button>
      </div>
    </form>
  )
}

function AdminDetail({ id, self, held, locale = "zh-CN", t, run, onChanged }: { id: string; self: boolean; held: readonly string[]; locale?: string; t: Translate; run: Run; onChanged: () => void }) {
  const detail = useConsoleLoad<AdminAccountDetail>(signal => adminConsoleAPI.admin(id, signal), id)
  const [notice, setNotice] = useState("")
  const after = (message: string) => { setNotice(message); detail.reload(); onChanged() }
  return (
    <div className="space-y-5 rounded-xl border p-5">
      <LoadState state={detail.state} permission="admin.manage" locale={locale} onRetry={detail.reload}>{({ account, audit }) => <>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">{account.email}</h2>
            <p className="font-mono text-xs text-muted-foreground">{account.id}</p>
          </div>
          <StatusBadge status={account.status} locale={locale} />
        </div>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Detail label={locale === "en-US" ? "Created" : "创建时间"}>{formatTime(account.createdAt, locale)}</Detail>
          <Detail label={locale === "en-US" ? "Last sign-in" : "最近登录"}>{formatTime(account.lastLoginAt, locale)}</Detail>
          {account.status === "pending" && <Detail label={locale === "en-US" ? "Activation link expires" : "激活链接有效至（过期后请重发）"}>{account.activationExpiresAt ? formatTime(account.activationExpiresAt, locale) : locale === "en-US" ? "No active link. Resend the email." : "无有效链接，请重发"}</Detail>}
        </dl>
        {notice && <p role="status" className="rounded-lg bg-muted p-3 text-sm">{notice}</p>}
        {self ? <p className="rounded-lg bg-muted p-3 text-sm">{t("admins.self")}</p> : <>
          <PermissionEditor key={account.permissions.join(",")} account={account} held={held} locale={locale} t={t} run={run} onSaved={() => after(locale === "en-US" ? "Permissions updated." : "权限已更新。")} />
          <div className="flex flex-wrap items-start gap-3">
            {account.status === "pending" && <ReasonAction optionalReason label={locale === "en-US" ? "Resend activation email" : "重发激活邮件"} confirmLabel={locale === "en-US" ? "Confirm resend" : "确认重发"} description={locale === "en-US" ? "The previous activation link becomes invalid immediately." : "重发后此前发出的激活链接立即失效。"} run={run} onSubmit={async () => { await adminConsoleAPI.resendActivation(id); after(locale === "en-US" ? "The activation email was resent and the old link is invalid." : "激活邮件已重新发送，旧链接已失效。") }} />}
            {account.status === "disabled"
              ? <ReasonAction label={locale === "en-US" ? "Restore account" : "恢复账号"} confirmLabel={locale === "en-US" ? "Confirm restore" : "确认恢复"} description={locale === "en-US" ? "You must hold every permission on this account. An account that was never activated still needs activation." : "恢复账号需要你持有该账号的全部权限；从未激活的账号恢复后仍需激活。"} run={run} onSubmit={async reason => { await adminConsoleAPI.setAdminStatus(id, false, reason); after(locale === "en-US" ? "The account was restored." : "账号已恢复。") }} />
              : <ReasonAction destructive label={locale === "en-US" ? "Disable account" : "停用账号"} confirmLabel={locale === "en-US" ? "Confirm disable" : "确认停用"} description={locale === "en-US" ? "All sessions and unused email links become invalid immediately." : "停用后该账号所有会话和未使用的邮件链接立即失效。"} run={run} onSubmit={async reason => { await adminConsoleAPI.setAdminStatus(id, true, reason); after(locale === "en-US" ? "The account was disabled." : "账号已停用。") }} />}
          </div>
        </>}
        <div className="space-y-2">
          <h3 className="text-sm font-semibold">{t("admins.audit")}</h3>
          {audit.length ? (
            <ul className="divide-y rounded-lg border text-sm">{audit.map(entry => (
              <li key={entry.id} className="space-y-1 px-3 py-2">
                <p>{actionLabels[entry.action] ? (locale === "en-US" ? actionLabels[entry.action].en : actionLabels[entry.action].zh) : entry.action}<span className="text-muted-foreground"> · {entry.actorEmail ?? (locale === "en-US" ? "System or CLI" : "系统或命令行")} · {formatTime(entry.occurredAt, locale)}</span></p>
                {entry.reason && <p className="text-xs text-muted-foreground">{locale === "en-US" ? "Reason" : "原因"}：{entry.reason}</p>}
                {entry.permissionsAfter && <p className="text-xs text-muted-foreground">{locale === "en-US" ? "Permissions" : "权限"}：{(entry.permissionsBefore ?? []).map(permission => permissionLabel(permission, locale)).join(locale === "en-US" ? ", " : "、") || (locale === "en-US" ? "None" : "无")} → {entry.permissionsAfter.map(permission => permissionLabel(permission, locale)).join(locale === "en-US" ? ", " : "、") || (locale === "en-US" ? "None" : "无")}</p>}
              </li>
            ))}</ul>
          ) : <Empty>{t("admins.noAudit")}</Empty>}
        </div>
      </>}</LoadState>
    </div>
  )
}

function PermissionEditor({ account, held, locale, t, run, onSaved }: { account: AdminAccount; held: readonly string[]; locale?: string; t: Translate; run: Run; onSaved: () => void }) {
  const [permissions, setPermissions] = useState(account.permissions as AdminPermission[])
  const changed = [...permissions].sort().join(",") !== [...account.permissions].sort().join(",")
  return (
    <div className="space-y-3 rounded-lg border p-4">
      <PermissionPicker held={held} selected={permissions} onChange={setPermissions} locale={locale} legend={t("admins.permissionLegend")} unavailable={t("admins.permissionUnavailable")} />
      {changed && <ReasonAction label={locale === "en-US" ? "Save permissions" : "保存权限"} confirmLabel={locale === "en-US" ? "Confirm save" : "确认保存"} description={locale === "en-US" ? "Permission changes take effect immediately and are recorded in the audit." : "权限变更立即生效并写入审计。"} run={run} onSubmit={async reason => { await adminConsoleAPI.setPermissions(account.id, permissions, reason); onSaved() }} />}
    </div>
  )
}
