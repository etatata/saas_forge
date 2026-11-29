"use client"
import { createContext, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react"
import { flushSync } from "react-dom"
import { usePathname } from "next/navigation"
import { Button } from "@/components/ui/button"
import { getAuthSession } from "../../../../packages/api-client/src/auth"
import { AdminSessionBoundary } from "../../../../packages/api-client/src/admin-boundary"
import { onSessionChange } from "../../../../packages/api-client/src/session-events"

export type AdminSession = { userId: string; email: string; permissions: readonly string[] }
const AdminSessionContext = createContext<AdminSession | null>(null)

export function useAdminSession() {
  const session = useContext(AdminSessionContext)
  if (!session) throw new Error("useAdminSession must be used inside AdminBoundary")
  return session
}

export function AdminBoundary({ children }: { children: (session: AdminSession) => ReactNode }) {
  const pathname = usePathname()
  const path = typeof window === "undefined" ? pathname : `${window.location.pathname}${window.location.search}`
  const locale = /^\/admin\/(zh-CN|en-US)(?:\/|$)/.exec(pathname)?.[1]
  const guard = useMemo(() => new AdminSessionBoundary({ session: () => getAuthSession("admin") }, { locale, pathname: path }), [locale, path])
  const state = useSyncExternalStore(guard.subscribe, guard.snapshot, guard.snapshot)
  useEffect(() => {
    const validate = () => void guard.check()
    validate()
    const suspend = () => flushSync(() => guard.invalidate())
    const visibility = () => { if (document.visibilityState === "hidden") suspend(); else validate() }
    const restore = (event: PageTransitionEvent) => { if (event.persisted) validate() }
    const off = onSessionChange("admin", () => { flushSync(() => guard.invalidate(true)); validate() })
    window.addEventListener("pagehide", suspend); window.addEventListener("focus", validate); window.addEventListener("pageshow", restore); document.addEventListener("visibilitychange", visibility)
    return () => { off(); guard.dispose(); window.removeEventListener("pagehide", suspend); window.removeEventListener("focus", validate); window.removeEventListener("pageshow", restore); document.removeEventListener("visibilitychange", visibility) }
  }, [guard])
  useEffect(() => {
    if (!state.destination) return
    if (state.destination === "reload") window.location.reload(); else window.location.replace(state.destination)
  }, [state.destination])
  const allowed = state.status === "allowed"
  const session = useMemo(() => ({ userId: state.userId, email: state.email, permissions: state.permissions }), [state.userId, state.email, state.permissions])
  return <>
    <div key={state.userId || "none"} hidden={!allowed} inert={!allowed}>{state.userId ? <AdminSessionContext value={session}>{children(session)}</AdminSessionContext> : null}</div>
    {!allowed && <main className="mx-auto flex min-h-svh max-w-lg flex-col justify-center gap-5 p-8">
      <h1 className="text-2xl font-semibold">{state.status === "checking" ? "正在核对后台访问权限…" : "当前页面无法继续访问"}</h1>
      <p role={state.status === "blocked" ? "alert" : "status"} className="text-sm text-muted-foreground">{state.error || "确认当前后台账号后继续。"}</p>
      {state.status === "blocked" && !state.destination && <><Button variant="outline" onClick={() => void guard.check()}>重新核对</Button><a href={locale ? `/admin/${locale}/login` : "/admin/login"} className="text-sm underline">后台登录</a></>}
    </main>}
  </>
}
