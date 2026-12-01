"use client"
import { useState, useSyncExternalStore, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { completeAdminActivation, startAdminActivation, type AdminActivationEnrollment } from "../../../../packages/api-client/src/admin-console"
import { errorMessage } from "./console-kit"
import { adminLocalePath } from "@/lib/admin-locale"
import { useTranslations } from "@/lib/intl-hooks"

const bytes = (value: string) => new TextEncoder().encode(value).length

const noSubscription = () => () => {}
const linkToken = () => new URLSearchParams(window.location.search).get("token") ?? ""

export function AdminActivation({ locale = "zh-CN" }: { locale?: string }) {
  const t = useTranslations("admin")
  const token = useSyncExternalStore(noSubscription, linkToken, () => null)
  const [enrollment, setEnrollment] = useState<AdminActivationEnrollment | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const [done, setDone] = useState(false)
  async function start() {
    if (pending || !token) return
    setPending(true); setError("")
    try { setEnrollment(await startAdminActivation(token)) } catch (reason) { setError(errorMessage(reason, locale, t)) } finally { setPending(false) }
  }
  async function complete(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !token) return
    const data = new FormData(event.currentTarget)
    const password = String(data.get("newPassword") ?? "")
    if (bytes(password) < 12 || bytes(password) > 72) { setError(t("auth.passwordLength")); return }
    if (password !== String(data.get("confirmPassword") ?? "")) { setError(t("auth.passwordMismatch")); return }
    setPending(true); setError("")
    try {
      await completeAdminActivation(token, password, String(data.get("code") ?? ""))
      setEnrollment(null); setDone(true)
      window.history.replaceState(null, "", window.location.pathname)
    } catch (reason) { setError(errorMessage(reason, locale, t)) } finally { setPending(false) }
  }
  if (token === null) return <p role="status" className="text-sm text-muted-foreground">{t("auth.reading")}</p>
  if (done) return (
    <div className="space-y-4">
      <p role="status" className="rounded-lg bg-muted p-3 text-sm">{t("auth.activated")}</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm font-medium text-primary underline">{t("auth.activateLogin")}</a>
    </div>
  )
  if (!token) return (
    <div className="space-y-4">
      <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{t("auth.missingToken")}</p>
      <a href={adminLocalePath(locale, "login")} className="block text-sm underline">{t("auth.back")}</a>
    </div>
  )
  return (
    <div className="space-y-6">
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      {!enrollment ? (
        <div className="space-y-4">
          <p className="text-sm leading-6">{t("auth.activationSteps")}</p>
          <Button onClick={() => void start()} disabled={pending}>{pending ? t("auth.working") : t("auth.start")}</Button>
        </div>
      ) : (
        <form method="post" onSubmit={complete} className="space-y-4">
          <div className="space-y-2 rounded-lg border p-4 text-sm">
            <p>{t("auth.activatingAccount")} · <span className="font-medium">{enrollment.email}</span></p>
            <p>{t("auth.manualKey")}</p>
            <p className="font-mono text-base tracking-wider break-all select-all" aria-label={t("auth.secret")}>{enrollment.secret}</p>
            <details><summary className="cursor-pointer text-xs text-muted-foreground">{t("auth.showUri")}</summary><p className="mt-2 font-mono text-xs break-all select-all">{enrollment.otpauthUri}</p></details>
            <p className="text-xs text-muted-foreground">{t("auth.secretInfo")}</p>
            <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => void start()}>{t("auth.regenerate")}</Button>
          </div>
          <label className="grid gap-2 text-sm">{t("auth.setPassword")}<Input name="newPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">{t("auth.confirmPassword")}<Input name="confirmPassword" type="password" autoComplete="new-password" required minLength={12} maxLength={72} disabled={pending} /></label>
          <label className="grid gap-2 text-sm">{t("auth.code")}<Input name="code" autoComplete="one-time-code" required inputMode="numeric" pattern="[0-9]{6}" maxLength={6} disabled={pending} /></label>
          <Button type="submit" disabled={pending}>{pending ? t("auth.activating") : t("auth.finish")}</Button>
        </form>
      )}
    </div>
  )
}
