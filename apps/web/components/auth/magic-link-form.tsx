"use client"

import { useEffect, useRef, useState, type FormEvent } from "react"
import { useSearchParams } from "next/navigation"
import { AuthError, consumeMagicLink, requestMagicLink } from "../../../../packages/api-client/src/auth"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { localeAuthPath } from "@/lib/locale-auth"

export function MagicLinkForm({ locale }: { locale: "zh-CN" | "en-US" }) {
  const token = useSearchParams()?.get("token") || ""
  return <MagicLinkFields key={token} locale={locale} token={token} />
}

function MagicLinkFields({ locale, token }: { locale: "zh-CN" | "en-US"; token: string }) {
  const [pending, setPending] = useState(Boolean(token))
  const consumption = useRef<ReturnType<typeof consumeMagicLink> | null>(null)
  const [notice, setNotice] = useState("")
  const [error, setError] = useState("")

  useEffect(() => {
    if (!token) return
    let active = true
    // Strict Mode replays the effect. Both subscriptions share the single-use request.
    consumption.current ??= consumeMagicLink("user", token)
    void consumption.current.then(() => {
      if (!active) return
      const login = localeAuthPath(locale, "login")
      window.history.replaceState(null, "", login)
      window.location.replace(login)
    }).catch(reason => {
      if (active) setError(reason instanceof AuthError ? reason.message : locale === "en-US" ? "This link is invalid or expired. Request a new one." : "链接无效或已过期，请重新申请。")
    }).finally(() => {
      if (active) setPending(false)
    })
    return () => { active = false }
  }, [locale, token])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const email = String(new FormData(form).get("email") ?? "").trim()
    setPending(true)
    setNotice("")
    setError("")
    try {
      await requestMagicLink(locale, email)
      form.reset()
      setNotice(locale === "en-US" ? "If the account is eligible, a link will arrive shortly." : "如果账号符合条件，登录链接会很快发送到邮箱。")
    } catch (reason) {
      setError(reason instanceof AuthError ? reason.message : locale === "en-US" ? "The request failed. Please try again." : "请求失败，请稍后重试。")
    } finally {
      setPending(false)
    }
  }

  return <form method="post" className="space-y-4" onSubmit={submit}>
    {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
    {notice && <p role="status" className="rounded-lg bg-muted p-3 text-sm">{notice}</p>}
    <label className="grid gap-2 text-sm">{locale === "en-US" ? "Email" : "邮箱"}<Input type="email" name="email" autoComplete="email" required maxLength={254} disabled={pending} /></label>
    <Button type="submit" className="w-full" disabled={pending}>{pending ? (locale === "en-US" ? "Sending…" : "发送中…") : locale === "en-US" ? "Send link" : "发送链接"}</Button>
  </form>
}
