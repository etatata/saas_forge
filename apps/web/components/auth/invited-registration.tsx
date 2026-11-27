"use client"

import { useRef, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { registerInvited } from "../../../../packages/api-client/src/registration"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { localeAuthPath } from "@/lib/locale-auth"

export function InvitedRegistration({ locale }: { locale?: string } = {}) {
  const [pending, setPending] = useState(false)
  const [complete, setComplete] = useState(false)
  const [error, setError] = useState("")
  const requestKey = useRef<string | null>(null)
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || complete) return
    const form = event.currentTarget
    const data = new FormData(form)
    const email = String(data.get("email") ?? "")
    const password = String(data.get("password") ?? "")
    const token = new URL(window.location.href).searchParams.get("token") ?? ""
    const passwordBytes = new TextEncoder().encode(password).length
    setError("")
    if (!token) { setError("请从邀请邮件中的链接进入；已完成注册可直接登录。"); return }
    if (passwordBytes < 12 || passwordBytes > 72) { setError("密码须为 12–72 个 UTF-8 字节。"); return }
    if (password !== String(data.get("confirmPassword") ?? "")) { setError("两次输入的密码不一致，请核对后重试。"); return }
    requestKey.current ??= crypto.randomUUID()
    setPending(true)
    try {
      await registerInvited({ email, password, token }, requestKey.current)
      form.reset()
      window.history.replaceState(null, "", window.location.pathname)
      setComplete(true)
    } catch (reason) {
      setError(reason instanceof AuthError ? reason.message : "连接失败，请保留输入后重试；如果注册已完成，可返回登录。")
    } finally { setPending(false) }
  }
  return complete ? (
    <div className="space-y-4">
      <p role="status" className="rounded-lg bg-muted p-4 text-sm leading-6">邮箱验证与注册已完成。登录后即可进入你的工作空间。</p>
      <p className="text-sm leading-6 text-muted-foreground">当前未配置试用赠送规则，未发放试用额度。如需了解额度开放安排，请联系邀请人。</p>
      <a href={locale ? localeAuthPath(locale, "login") : "/login"} className="block text-sm font-medium text-primary underline">前往登录</a>
    </div>
  ) : (
    <form method="post" className="space-y-4" onSubmit={submit}>
      <p className="text-sm leading-6 text-muted-foreground">请填写收到邀请的邮箱，显式确认邮箱验证并设置密码。邀请七天内有效。</p>
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      <label className="grid gap-2 text-sm">受邀邮箱<Input type="email" name="email" autoComplete="email" required maxLength={254} disabled={pending} /></label>
      <label className="grid gap-2 text-sm">密码（12–72 字节）<Input type="password" name="password" autoComplete="new-password" required maxLength={72} disabled={pending} /></label>
      <label className="grid gap-2 text-sm">确认密码<Input type="password" name="confirmPassword" autoComplete="new-password" required maxLength={72} disabled={pending} /></label>
      <Button type="submit" className="w-full" disabled={pending}>{pending ? "正在完成注册…" : "验证邮箱并注册"}</Button>
      <p className="text-xs leading-5 text-muted-foreground">没有有效邀请不能注册。链接过期、撤销或投递失败时，请联系邀请人重新签发。</p>
      <a href={locale ? localeAuthPath(locale, "login") : "/login"} className="block text-sm underline">已有账号，返回登录</a>
    </form>
  )
}
