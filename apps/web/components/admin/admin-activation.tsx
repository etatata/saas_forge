"use client"
import { useState, useSyncExternalStore, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { completeAdminActivation, startAdminActivation, type AdminActivationEnrollment } from "../../../../packages/api-client/src/admin-console"
import { errorMessage } from "./console-kit"
import { adminLocalePath } from "@/lib/admin-locale"

const bytes = (value: string) => new TextEncoder().encode(value).length

const noSubscription = () => () => {}
const linkToken = () => new URLSearchParams(window.location.search).get("token") ?? ""

export function AdminActivation({ locale = "zh-CN" }: { locale?: string }) {
  const token = useSyncExternalStore(noSubscription, linkToken, () => null)
  const [enrollment, setEnrollment] = useState<AdminActivationEnrollment | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const [done, setDone] = useState(false)
  async function start() {
    if (pending || !token) return
    setPending(true); setError("")
    try { setEnrollment(await startAdminActivation(token)) } catch (reason) { setError(errorMessage(reason)) } finally { setPending(false) }
  }
  async function complete(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !token) return
    const data = new FormData(event.currentTarget)
    const password = String(data.get("newPassword") ?? "")
    if (bytes(password) < 12 || bytes(password) > 72) { setError("密码长度需为 12–72 字节。"); return }
    if (password !== String(data.get("confirmPassword") ?? "")) { setError("两次输入的密码不一致。"); return }
    setPending(true); setError("")
    try {
      await completeAdminActivation(token, password, String(data.get("code") ?? ""))
      setEnrollment(null); setDone(true)
      window.history.replaceState(null, "", window.location.pathname)
    } catch (reason) { setError(errorMessage(reason)) } finally { setPending(false) }
  }
  if (token === null) return <p role="status" className="text-sm text-muted-foreground">正在读取激活链接…</p>
  if (done) return (
    <div className="space-y-4">
      <p role="status" className="rounded-lg bg-muted p-3 text-sm">账号已激活。请使用邮箱、新密码和验证器中的新验证码登录。</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm font-medium text-primary underline">前往后台登录</a>
    </div>
  )
  if (!token) return (
    <div className="space-y-4">
      <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">激活链接不完整，请从激活邮件中重新打开，或联系账号管理员重发。</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm underline">返回登录</a>
    </div>
  )
  return (
    <div className="space-y-6">
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      {!enrollment ? (
        <div className="space-y-4">
          <p className="text-sm leading-6">激活分两步：先在验证器应用中添加 MFA 密钥，再设置登录密码并输入验证码。链接 24 小时内有效且只能使用一次。</p>
          <Button onClick={() => void start()} disabled={pending}>{pending ? "处理中…" : "开始激活"}</Button>
        </div>
      ) : (
        <form onSubmit={complete} className="space-y-4">
          <div className="space-y-2 rounded-lg border p-4 text-sm">
            <p>激活账号：<span className="font-medium">{enrollment.email}</span></p>
            <p>在验证器应用中手动添加以下密钥（基于时间，6 位，30 秒）：</p>
            <p className="font-mono text-base tracking-wider break-all select-all" aria-label="MFA 密钥">{enrollment.secret}</p>
            <details><summary className="cursor-pointer text-xs text-muted-foreground">显示配置链接（可复制到支持 otpauth 的应用）</summary><p className="mt-2 font-mono text-xs break-all select-all">{enrollment.otpauthUri}</p></details>
            <p className="text-xs text-muted-foreground">密钥只在此页面显示，离开后不会再次展示；如需更换，可重新生成，旧密钥立即作废。</p>
            <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => void start()}>重新生成密钥</Button>
          </div>
          <label className="grid gap-2 text-sm">设置密码（12–72 字节）<Input name="newPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">再次输入密码<Input name="confirmPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">验证器中的 6 位验证码<Input name="code" autoComplete="one-time-code" required inputMode="numeric" pattern="[0-9]{6}" maxLength={6} disabled={pending} /></label>
          <Button type="submit" disabled={pending}>{pending ? "激活中…" : "完成激活"}</Button>
        </form>
      )}
    </div>
  )
}
