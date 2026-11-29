"use client"

import { useEffect, useState, type FormEvent } from "react"
import { authRequest, getAuthSession, AuthError, startOAuth, type AuthSession, type OAuthProvider } from "../../../../packages/api-client/src/auth"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { createOAuthVerifier, oauthStorageKey } from "@/lib/oauth"
import { localeAuthPath, localeOAuthCallbackPath } from "@/lib/locale-auth"
import { adminLocalePath } from "@/lib/admin-locale"

type Mode = "login" | "verify_email" | "reset_password"
type Domain = "user" | "admin"
const consoles: Record<Domain, { login: string; home: { href: string; label: string } }> = {
  user: { login: "/zh-CN/login", home: { href: "/zh-CN/app", label: "进入工作空间" } },
  admin: { login: "/admin/login", home: { href: "/admin", label: "进入运营后台" } },
}
function message(error: unknown) { return error instanceof AuthError ? error.message : "网络连接失败，请保留输入并重试。" }

export function AuthPanel({ domain, mode = "login", locale }: { domain: Domain; mode?: Mode; locale?: string }) {
  const login = domain === "user" && locale ? localeAuthPath(locale, "login") : domain === "admin" && locale ? adminLocalePath(locale, "login") : consoles[domain].login
  const home = domain === "user" && locale ? { href: `/${locale}/app`, label: "进入控制台" } : domain === "admin" && locale ? { href: adminLocalePath(locale), label: "进入运营后台" } : consoles[domain].home
  const [session, setSession] = useState<AuthSession | null>(null)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState("")
  const [error, setError] = useState("")
  useEffect(() => {
    if (mode !== "login") return
    let active = true
    getAuthSession(domain).then(value => { if (active) setSession(value) }).catch(reason => {
      if (active && !(reason instanceof AuthError && reason.code === "UNAUTHENTICATED")) setError(message(reason))
    })
    return () => { active = false }
  }, [domain, mode])
  async function perform(event: FormEvent<HTMLFormElement>, action: "login" | "logout" | "request" | "consume" | "reauth" | "password") {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const data = new FormData(form)
    const text = (key: string) => String(data.get(key) ?? "")
    setPending(true); setError(""); setNotice("")
    try {
      if (action === "login") {
        setSession(await authRequest(domain, "login", { email: text("email"), password: text("password"), ...(domain === "admin" ? { code: text("code") } : {}) }))
        form.reset()
      } else if (action === "logout") {
        await authRequest(domain, "logout", undefined)
        setSession(null); form.reset(); window.location.replace(login)
      } else if (action === "request") {
        await authRequest(domain, "email/request", { email: text("email"), purpose: text("purpose") as "verify_email" | "reset_password" })
        setNotice("请求已受理。如果账号符合条件，将向该邮箱发送链接，请检查收件箱。")
      } else if (action === "consume") {
        if (mode === "login") return
        const token = new URL(window.location.href).searchParams.get("token") ?? ""
        await authRequest(domain, "email/consume", { token, purpose: mode, ...(mode === "reset_password" ? { newPassword: text("newPassword") } : {}) })
        window.history.replaceState(null, "", window.location.pathname)
        form.reset(); setNotice(mode === "verify_email" ? "邮箱已验证，请返回登录。" : "密码已更新，旧会话已撤销，请重新登录。")
      } else if (action === "reauth") {
        await authRequest(domain, "reauth", { password: text("password"), ...(domain === "admin" ? { code: text("code") } : {}) })
        form.reset(); setNotice("重新验证成功，有效期为五分钟。")
      } else {
        await authRequest(domain, "password", { currentPassword: text("currentPassword"), newPassword: text("newPassword") })
        form.reset(); setSession(null); window.location.replace(login)
      }
    } catch (reason) {
      if (reason instanceof AuthError && reason.code === "UNAUTHENTICATED" && action !== "login") setSession(null)
      setError(message(reason))
    } finally { setPending(false) }
  }
  async function beginOAuth(provider: OAuthProvider) {
    if (pending || domain !== "user" || !locale) return
    setPending(true); setError(""); setNotice("")
    try {
      const codeVerifier = createOAuthVerifier()
      const redirectURI = `${window.location.origin}${localeOAuthCallbackPath(locale)}`
      const result = await startOAuth(domain, provider, redirectURI, codeVerifier)
      const authorizationURL = result.authorizationUrl ?? result.authorizationURL
      if (!authorizationURL) throw new AuthError("SERVICE_UNAVAILABLE")
      const returnTo = new URL(window.location.href).searchParams.get("returnTo") ?? ""
      window.sessionStorage.setItem(oauthStorageKey, JSON.stringify({ provider, redirectURI, codeVerifier, returnTo }))
      window.location.assign(authorizationURL)
    } catch (reason) {
      setError(message(reason))
      setPending(false)
    }
  }
  const field = (name: string, label: string, type = "text", autoComplete?: string) => (
    <label className="grid gap-2 text-sm">{label}<Input name={name} type={type} autoComplete={autoComplete} required disabled={pending} maxLength={name === "code" ? 6 : name.includes("Password") || name === "password" ? 72 : 254} minLength={name === "newPassword" ? 12 : undefined} inputMode={name === "code" ? "numeric" : undefined} pattern={name === "code" ? "[0-9]{6}" : undefined} /></label>
  )
  return (
    <div className="space-y-6">
      {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      {notice && <p role="status" className="rounded-lg bg-muted p-3 text-sm">{notice}</p>}
      {mode !== "login" ? <form method="post" className="space-y-4" onSubmit={event => perform(event, "consume")}>
        {mode === "reset_password" && field("newPassword", "新密码（12–72 字节）", "password", "new-password")}
        <Button type="submit" disabled={pending || !!notice}>{pending ? "处理中…" : mode === "verify_email" ? "确认验证邮箱" : "更新密码"}</Button>
        <a href={login} className="block text-sm underline">返回登录</a>
      </form> : session ? <>
        <p className="text-sm">已登录：{session.email}</p>
        <a href={home.href} className="block text-sm font-medium text-primary underline">{home.label}</a>
        <form method="post" onSubmit={event => perform(event, "logout")}><Button type="submit" disabled={pending}>安全退出</Button></form>
        <details><summary className="cursor-pointer text-sm">重新验证与修改密码</summary>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "reauth")}>
            {field("password", "当前密码", "password", "current-password")}
            {domain === "admin" && field("code", "新的 MFA 验证码", "text", "one-time-code")}
            <Button type="submit" disabled={pending}>重新验证</Button>
          </form>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "password")}>
            {field("currentPassword", "当前密码", "password", "current-password")}
            {field("newPassword", "新密码（12–72 字节）", "password", "new-password")}
            <Button type="submit" disabled={pending}>修改密码并退出全部会话</Button>
          </form>
        </details>
      </> : <>
        <form method="post" className="space-y-4" onSubmit={event => perform(event, "login")}>
          {field("email", "邮箱", "email", "username")}
          {field("password", "密码", "password", "current-password")}
          {domain === "admin" && field("code", "MFA 验证码", "text", "one-time-code")}
          <Button type="submit" disabled={pending}>{pending ? "登录中…" : "登录"}</Button>
        </form>
        <details><summary className="cursor-pointer text-sm text-muted-foreground">验证邮箱 / 忘记密码</summary>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "request")}>
            {field("email", "账号邮箱", "email", "email")}
            <label className="grid gap-2 text-sm">申请链接<select name="purpose" disabled={pending} className="rounded-lg border bg-background p-2"><option value="reset_password">找回密码</option><option value="verify_email">验证邮箱</option></select></label>
            <Button type="submit" disabled={pending}>申请邮件链接</Button>
          </form>
        </details>
        {domain === "user" && locale && <div className="space-y-3 border-t pt-5">
          <p className="text-sm text-muted-foreground">或使用其他方式登录</p>
          <div className="grid gap-2 sm:grid-cols-2">
            <Button type="button" variant="outline" disabled={pending} onClick={() => void beginOAuth("google")}>Google</Button>
            <Button type="button" variant="outline" disabled={pending} onClick={() => void beginOAuth("github")}>GitHub</Button>
          </div>
          <a href={localeAuthPath(locale, "magic-link")} className="block text-sm underline">使用魔法链接登录</a>
        </div>}
      </>}
    </div>
  )
}
