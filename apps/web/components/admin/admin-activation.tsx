"use client"
import { useState, useSyncExternalStore, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { completeAdminActivation, startAdminActivation, type AdminActivationEnrollment } from "../../../../packages/api-client/src/admin-console"
import { errorMessage } from "./console-kit"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { adminLocalePath } from "@/lib/admin-locale"

const bytes = (value: string) => new TextEncoder().encode(value).length

const noSubscription = () => () => {}
const linkToken = () => new URLSearchParams(window.location.search).get("token") ?? ""

export function AdminActivation({ locale = "zh-CN" }: { locale?: string }) {
  const copy = adminAuthMessages(locale)
  const token = useSyncExternalStore(noSubscription, linkToken, () => null)
  const [enrollment, setEnrollment] = useState<AdminActivationEnrollment | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const [done, setDone] = useState(false)
  async function start() {
    if (pending || !token) return
    setPending(true); setError("")
    try { setEnrollment(await startAdminActivation(token)) } catch (reason) { setError(errorMessage(reason, locale)) } finally { setPending(false) }
  }
  async function complete(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !token) return
    const data = new FormData(event.currentTarget)
    const password = String(data.get("newPassword") ?? "")
    if (bytes(password) < 12 || bytes(password) > 72) { setError(copy.passwordLength); return }
    if (password !== String(data.get("confirmPassword") ?? "")) { setError(copy.passwordMismatch); return }
    setPending(true); setError("")
    try {
      await completeAdminActivation(token, password, String(data.get("code") ?? ""))
      setEnrollment(null); setDone(true)
      window.history.replaceState(null, "", window.location.pathname)
    } catch (reason) { setError(errorMessage(reason, locale)) } finally { setPending(false) }
  }
  if (token === null) return <p role="status" className="text-sm text-muted-foreground">{copy.reading}</p>
  if (done) return (
    <div className="space-y-4">
      <p role="status" className="rounded-lg bg-muted p-3 text-sm">{copy.activated}</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm font-medium text-primary underline">{copy.activateLogin}</a>
    </div>
  )
  if (!token) return (
    <div className="space-y-4">
      <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{copy.missingToken}</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm underline">{copy.back}</a>
    </div>
  )
  return (
    <div className="space-y-6">
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      {!enrollment ? (
        <div className="space-y-4">
          <p className="text-sm leading-6">{copy.activationSteps}</p>
          <Button onClick={() => void start()} disabled={pending}>{pending ? copy.working : copy.start}</Button>
        </div>
      ) : (
        <form method="post" onSubmit={complete} className="space-y-4">
          <div className="space-y-2 rounded-lg border p-4 text-sm">
            <p>{copy.activatingAccount} · <span className="font-medium">{enrollment.email}</span></p>
            <p>{copy.manualKey}</p>
            <p className="font-mono text-base tracking-wider break-all select-all" aria-label={copy.secret}>{enrollment.secret}</p>
            <details><summary className="cursor-pointer text-xs text-muted-foreground">{copy.showUri}</summary><p className="mt-2 font-mono text-xs break-all select-all">{enrollment.otpauthUri}</p></details>
            <p className="text-xs text-muted-foreground">{copy.secretInfo}</p>
            <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => void start()}>{copy.regenerate}</Button>
          </div>
          <label className="grid gap-2 text-sm">{copy.setPassword}<Input name="newPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">{copy.confirmPassword}<Input name="confirmPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">{copy.code}<Input name="code" autoComplete="one-time-code" required inputMode="numeric" pattern="[0-9]{6}" maxLength={6} disabled={pending} /></label>
          <Button type="submit" disabled={pending}>{pending ? copy.activating : copy.finish}</Button>
        </form>
      )}
    </div>
  )
}
