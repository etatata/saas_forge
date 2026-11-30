"use client"

import { useRef, useState, type FormEvent } from "react"
import { FormField } from "@/components/ui/form-field"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { registerPublic } from "../../../../packages/api-client/src/registration"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { localeAuthPath } from "@/lib/locale-auth"

export function PublicRegistration({ locale }: { locale?: string } = {}) {
  const [pending, setPending] = useState(false)
  const [complete, setComplete] = useState(false)
  const [error, setError] = useState("")
  const [invalidField, setInvalidField] = useState("")
  const requestKey = useRef<string | null>(null)
  const isEnglish = locale === "en-US"

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || complete) return
    const form = event.currentTarget
    const data = new FormData(form)
    const email = String(data.get("email") ?? "")
    const password = String(data.get("password") ?? "")
    setError("")
    setInvalidField("")
    function invalid(name: string, message: string) {
      setInvalidField(name)
      setError(message)
      const control = form.elements.namedItem(name)
      if (control instanceof HTMLInputElement) control.focus()
    }
    const passwordBytes = new TextEncoder().encode(password).length
    if (passwordBytes < 12 || passwordBytes > 72) {
      invalid("password", isEnglish ? "Password must be 12–72 UTF-8 bytes." : "密码须为 12–72 个 UTF-8 字节。")
      return
    }
    if (password !== String(data.get("confirmPassword") ?? "")) {
      invalid("confirmPassword", isEnglish ? "The passwords do not match." : "两次输入的密码不一致，请核对后重试。")
      return
    }
    requestKey.current ??= crypto.randomUUID()
    setPending(true)
    try {
      await registerPublic({ email, password }, requestKey.current)
      form.reset()
      setComplete(true)
    } catch (reason) {
      setError(reason instanceof AuthError ? reason.message : (isEnglish ? "Connection failed. Keep your input and try again." : "连接失败，请保留输入后重试。"))
    } finally {
      setPending(false)
    }
  }

  if (complete) {
    return <div className="space-y-4"><p role="status" className="rounded-lg bg-muted p-4 text-sm leading-6">{isEnglish ? "Check your inbox to verify your email before signing in." : "请检查收件箱并验证邮箱，验证完成后再登录。"}</p><a href={localeAuthPath(locale ?? "zh-CN", "login")} className="block text-sm font-medium text-primary underline">{isEnglish ? "Go to sign in" : "前往登录"}</a></div>
  }

  return <form method="post" className="space-y-4" onSubmit={submit}>
    <p className="text-sm leading-6 text-muted-foreground">{isEnglish ? "Create an account with your email. A verification link will be sent before your first sign-in." : "使用邮箱创建账户。首次登录前需要完成邮箱验证。"}</p>
    {error && !invalidField && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
    <FormField id="registration-email" label={isEnglish ? "Email" : "邮箱"} error={invalidField === "email" ? error : undefined}><Input type="email" name="email" autoComplete="email" required maxLength={254} disabled={pending} /></FormField>
    <FormField id="registration-password" label={isEnglish ? "Password (12–72 bytes)" : "密码（12–72 字节）"} error={invalidField === "password" ? error : undefined}><Input type="password" name="password" autoComplete="new-password" required maxLength={72} disabled={pending} /></FormField>
    <FormField id="registration-confirmPassword" label={isEnglish ? "Confirm password" : "确认密码"} error={invalidField === "confirmPassword" ? error : undefined}><Input type="password" name="confirmPassword" autoComplete="new-password" required maxLength={72} disabled={pending} /></FormField>
    <Button type="submit" className="w-full" disabled={pending}>{pending ? (isEnglish ? "Creating account…" : "正在创建账户…") : (isEnglish ? "Create account" : "创建账户")}</Button>
    <a href={localeAuthPath(locale ?? "zh-CN", "login")} className="block text-sm underline">{isEnglish ? "Already have an account? Sign in" : "已有账号，返回登录"}</a>
  </form>
}
