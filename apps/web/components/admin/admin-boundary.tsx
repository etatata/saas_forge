"use client"
import { createContext, useContext, useEffect, useMemo, useSyncExternalStore, type ReactNode } from "react"
import { flushSync } from "react-dom"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { adminErrorMessage } from "@/lib/admin-messages"
import { usePathname, useSearchParams } from "next/navigation"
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

export function AdminBoundary({ children, locale = "zh-CN" }: { children: (session: AdminSession) => ReactNode; locale?: string }) {
  const pathname = usePathname()
  const search = useSearchParams().toString()
  const path = pathname + (search ? `?${search}` : "")
  const copy = adminAuthMessages(locale)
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
      <h1 className="text-2xl font-semibold">{state.status === "checking" ? copy.checking : copy.blocked}</h1>
      <p role={state.status === "blocked" ? "alert" : "status"} className="text-sm text-muted-foreground">{state.error === "SESSION_CHANGED" ? copy.changed : state.error ? adminErrorMessage(locale, state.error) : copy.checkHint}</p>
      {state.status === "blocked" && !state.destination && <><Button variant="outline" onClick={() => void guard.check()}>{copy.retry}</Button><a href={locale ? `/admin/${locale}/login` : "/admin/login"} className="text-sm underline">{copy.adminLogin}</a></>}
    </main>}
  </>
}
