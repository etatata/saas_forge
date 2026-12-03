"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { authRequest, getAuthSession, AuthError, startOAuth, type AuthSession, type OAuthProvider } from "../../../../packages/api-client/src/auth"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { createOAuthVerifier, oauthStorageKey } from "@/lib/oauth"
import { localeAuthPath, localeOAuthCallbackPath } from "@/lib/locale-auth"
import { sameLocaleReturnTo } from "@/lib/default-workspace-navigation"
import { useAfterUserSignIn } from "./default-workspace-context"
import { adminLocalePath, safeAdminReturnTo } from "@/lib/admin-locale"
import { useTranslations } from "@/lib/intl-hooks"

type Mode = "login" | "verify_email" | "reset_password"
type Domain = "user" | "admin"
const consoles: Record<Domain, { login: string; home: { href: string; label: string } }> = {
  user: { login: "/en-US/login", home: { href: "/en-US/app", label: "进入工作空间" } },
  admin: { login: "/en-US/admin/login", home: { href: "/en-US/admin", label: "进入运营后台" } },
}

function userAuthMessages(t: (key: string) => string) {
  return {
    goToConsole: t("goToConsole"), network: t("network"), invalidLogin: t("error.UNAUTHENTICATED"), requestAccepted: t("requestAccepted"), verified: t("verified"),
    passwordUpdated: t("passwordUpdated"), reauthenticated: t("reauthenticated"), newPassword: t("newPassword"), working: t("working"),
    confirmEmail: t("confirmEmail"), updatePassword: t("updatePassword"), back: t("back"), signedIn: t("signedIn"), logout: t("logout"),
    security: t("security"), currentPassword: t("currentPassword"), freshCode: t("freshCode"), reauth: t("reauth"), changePassword: t("changePassword"),
    email: t("email"), password: t("password"), mfa: t("mfa"), signingIn: t("signingIn"), signIn: t("signIn"), accountHelp: t("accountHelp"),
    accountEmail: t("accountEmail"), requestLink: t("requestLink"), recover: t("recover"), requestEmail: t("requestEmail"), verify: t("verify"),
  }
}

function adminAuthMessages(t: (key: string) => string) {
  return {
    goToConsole: t("auth.goToConsole"), network: t("auth.network"), invalidLogin: t("auth.invalidLogin"), requestAccepted: t("auth.requestAccepted"), verified: t("auth.verified"),
    passwordUpdated: t("auth.passwordUpdated"), reauthenticated: t("auth.reauthenticated"), newPassword: t("auth.newPassword"), working: t("auth.working"),
    confirmEmail: t("auth.confirmEmail"), updatePassword: t("auth.updatePassword"), back: t("auth.back"), signedIn: t("auth.signedIn"), logout: t("auth.logout"),
    security: t("auth.security"), currentPassword: t("auth.currentPassword"), freshCode: t("auth.freshCode"), reauth: t("auth.reauth"), changePassword: t("auth.changePassword"),
    email: t("auth.email"), password: t("auth.password"), mfa: t("auth.mfa"), signingIn: t("auth.signingIn"), signIn: t("auth.signIn"), accountHelp: t("auth.accountHelp"),
    accountEmail: t("auth.accountEmail"), requestLink: t("auth.requestLink"), recover: t("auth.recover"), requestEmail: t("auth.requestEmail"), verify: t("auth.verify"),
  }
}

function failureMessage(domain: Domain, locale: string | undefined, error: unknown, login = false, translate?: (key: string) => string, adminTranslate?: (key: string) => string) {
  const copy = domain === "admin" ? adminAuthMessages(adminTranslate ?? (() => "")) : userAuthMessages(translate ?? (() => ""))
  if (!(error instanceof AuthError)) return copy.network
  if (domain === "user") return translate?.(`error.${error.code}`) ?? copy.network
  if (login && error.code === "UNAUTHENTICATED") return copy.invalidLogin
  return adminTranslate?.(`errors.${error.code}`) ?? copy.network
}

export function AuthPanel({ domain, mode = "login", locale, returnTo }: { domain: Domain; mode?: Mode; locale?: string; returnTo?: string }) {
  const t = useTranslations("auth")
  const adminT = useTranslations("admin")
  const copy = domain === "admin" ? adminAuthMessages(adminT) : userAuthMessages(t)
  const returnTarget = domain === "admin" ? (safeAdminReturnTo(returnTo) ? returnTo : undefined) : sameLocaleReturnTo(returnTo, locale ?? "zh-CN") || undefined
  const login = domain === "user" && locale ? localeAuthPath(locale, "login") : domain === "admin" && locale ? adminLocalePath(locale, "login") : consoles[domain].login
  const home = domain === "user" && locale ? { href: returnTarget ?? `/${locale}/app`, label: copy.goToConsole } : domain === "admin" && locale ? { href: returnTarget ?? adminLocalePath(locale), label: copy.goToConsole } : consoles[domain].home
  const finish = useAfterUserSignIn()
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const [session, setSession] = useState<AuthSession | null>(null)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState("")
  const [error, setError] = useState("")
  useEffect(() => {
    if (mode !== "login") return
    let active = true
    getAuthSession(domain).then(value => { if (active) setSession(domain === "admin" && value.identityDomain !== "admin" ? null : value) }).catch(reason => {
      if (active && !(reason instanceof AuthError && (reason.code === "UNAUTHENTICATED" || reason.code === "AUTH_REQUIRED"))) setError(failureMessage(domain, locale, reason, false, t, adminT))
    })
    return () => { active = false }
  }, [domain, mode, locale])
  async function perform(event: FormEvent<HTMLFormElement>, action: "login" | "logout" | "request" | "consume" | "reauth" | "password") {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const data = new FormData(form)
    const text = (key: string) => String(data.get(key) ?? "")
    setPending(true); setError(""); setNotice("")
    try {
      if (action === "login") {
        const authenticated = await authRequest(domain, "login", { email: text("email"), password: text("password"), ...(domain === "admin" ? { code: text("code") } : {}) })
        if (authenticated.identityDomain !== domain) throw new AuthError("UNAUTHENTICATED")
        setSession(authenticated)
        if (domain === "user") await finish(locale ?? "zh-CN", returnTarget, () => mounted.current, authenticated)
        else if (returnTarget) window.location.replace(returnTarget)
        form.reset()
      } else if (action === "logout") {
        await authRequest(domain, "logout", undefined)
        setSession(null); form.reset(); window.location.replace(login)
      } else if (action === "request") {
        await authRequest(domain, "email/request", { email: text("email"), purpose: text("purpose") as "verify_email" | "reset_password" })
        setNotice(copy.requestAccepted)
      } else if (action === "consume") {
        if (mode === "login") return
        const token = new URL(window.location.href).searchParams.get("token") ?? ""
        await authRequest(domain, "email/consume", { token, purpose: mode, ...(mode === "reset_password" ? { newPassword: text("newPassword") } : {}) })
        window.history.replaceState(null, "", window.location.pathname)
        form.reset(); setNotice(mode === "verify_email" ? copy.verified : copy.passwordUpdated)
      } else if (action === "reauth") {
        if (domain === "admin") await authRequest("admin", "reauth", { code: text("code") })
        else await authRequest("user", "reauth", { password: text("password") })
        form.reset(); setNotice(copy.reauthenticated)
      } else {
        await authRequest(domain, "password", { currentPassword: text("currentPassword"), newPassword: text("newPassword") })
        form.reset(); setSession(null); window.location.replace(login)
      }
    } catch (reason) {
      if (reason instanceof AuthError && (reason.code === "UNAUTHENTICATED" || reason.code === "AUTH_REQUIRED") && action !== "login") setSession(null)
      setError(failureMessage(domain, locale, reason, action === "login", t, adminT))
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
      setError(reason instanceof AuthError ? reason.message : copy.network)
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
        {mode === "reset_password" && field("newPassword", copy.newPassword, "password", "new-password")}
        <Button type="submit" disabled={pending || !!notice}>{pending ? copy.working : mode === "verify_email" ? copy.confirmEmail : copy.updatePassword}</Button>
        <a href={login} className="block text-sm underline">{copy.back}</a>
      </form> : session ? <>
        <p className="text-sm">{copy.signedIn} · {session.email}</p>
        <a href={home.href} className="block text-sm font-medium text-primary underline">{home.label}</a>
        <form method="post" onSubmit={event => perform(event, "logout")}><Button type="submit" disabled={pending}>{copy.logout}</Button></form>
        <details><summary className="cursor-pointer text-sm">{copy.security}</summary>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "reauth")}>
            {domain === "admin" ? field("code", copy.freshCode, "text", "one-time-code") : field("password", copy.currentPassword, "password", "current-password")}
            <Button type="submit" disabled={pending}>{copy.reauth}</Button>
          </form>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "password")}>
            {field("currentPassword", copy.currentPassword, "password", "current-password")}
            {field("newPassword", copy.newPassword, "password", "new-password")}
            <Button type="submit" disabled={pending}>{copy.changePassword}</Button>
          </form>
        </details>
      </> : <>
        <form method="post" className="space-y-4" onSubmit={event => perform(event, "login")}>
          {field("email", copy.email, "email", "username")}
          {field("password", copy.password, "password", "current-password")}
          {domain === "admin" && field("code", copy.mfa, "text", "one-time-code")}
          <Button type="submit" disabled={pending}>{pending ? copy.signingIn : copy.signIn}</Button>
        </form>
        <details><summary className="cursor-pointer text-sm text-muted-foreground">{copy.accountHelp}</summary>
          <form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "request")}>
            {field("email", copy.accountEmail, "email", "email")}
            <label className="grid gap-2 text-sm">{copy.requestLink}<NativeSelect name="purpose" disabled={pending}><option value="reset_password">{copy.recover}</option><option value="verify_email">{copy.verify}</option></NativeSelect></label>
            <Button type="submit" disabled={pending}>{copy.requestEmail}</Button>
          </form>
        </details>
        {domain === "user" && locale && <div className="space-y-3 border-t pt-5">
          <p className="text-sm text-muted-foreground">{t("otherMethods")}</p>
          <div className="grid gap-2 sm:grid-cols-2">
            <Button type="button" variant="outline" disabled={pending} onClick={() => void beginOAuth("google")}>Google</Button>
            <Button type="button" variant="outline" disabled={pending} onClick={() => void beginOAuth("github")}>GitHub</Button>
          </div>
          <a href={localeAuthPath(locale, "magic-link")} className="block text-sm underline">{t("magicLink")}</a>
        </div>}
      </>}
    </div>
  )
}
