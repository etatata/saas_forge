"use client"

import { useCallback, useEffect, useState, useSyncExternalStore, type ReactNode } from "react"
import { flushSync } from "react-dom"
import { usePathname } from "next/navigation"
import { Button } from "@/components/ui/button"
import { SessionBoundary, cacheScope } from "../../../../packages/api-client/src/session-boundary"
import { teamAPI } from "../../../../packages/api-client/src/team"
import { onSessionChange } from "../../../../packages/api-client/src/session-events"
import { alignBrowserActionRecovery, clearBrowserActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { resolveLocale } from "@/lib/i18n"
import { userAppPath } from "@/lib/user-surface"
import { DefaultWorkspaceScope, useDefaultWorkspaceStore } from "./default-workspace-context"
import { UserSessionScope } from "./user-session-context"
import { useTranslations } from "next-intl"

function localeFromPath(path: string) {
  return resolveLocale(path.split("/")[1] ?? "")
}

function workspacePath(path: string) {
  const match = /^\/[^/]+\/app\/workspaces\/([^/]+)(?:\/|$)/.exec(path)
  return match ? decodeURIComponent(match[1]) : undefined
}

export function UserBoundary({ children }: { children: ReactNode }) {
  const path = usePathname()
  const t = useTranslations("userConsole")
  const workspaceT = useTranslations("workspace")
  const locale = localeFromPath(path)
  const protectedRoute = /^\/[^/]+\/app(?:\/|$)/.test(path)
  const defaults = useDefaultWorkspaceStore()
  const [guard] = useState(() => new SessionBoundary(teamAPI, () => { defaults?.clear(); clearBrowserActionRecovery() }, alignBrowserActionRecovery))
  const state = useSyncExternalStore(guard.subscribe, guard.snapshot, guard.snapshot)
  const validate = useCallback(() => {
    if (protectedRoute) void guard.check(path, path + window.location.search + window.location.hash)
  }, [guard, path, protectedRoute])
  useEffect(() => {
    validate()
    const suspend = () => { if (protectedRoute) flushSync(() => guard.invalidate()) }
    const visibility = () => { if (document.visibilityState === "hidden") suspend(); else validate() }
    const restore = (event: PageTransitionEvent) => { if (event.persisted) validate() }
    const off = onSessionChange("user", () => {
      if (protectedRoute) { flushSync(() => guard.invalidate(true)); validate() }
      else window.location.reload()
    })
    window.addEventListener("pagehide", suspend)
    window.addEventListener("focus", validate)
    window.addEventListener("pageshow", restore)
    document.addEventListener("visibilitychange", visibility)
    return () => {
      off()
      guard.dispose()
      window.removeEventListener("pagehide", suspend)
      window.removeEventListener("focus", validate)
      window.removeEventListener("pageshow", restore)
      document.removeEventListener("visibilitychange", visibility)
    }
  }, [guard, protectedRoute, validate])
  useEffect(() => {
    if (!protectedRoute || !state.destination) return
    if (state.destination === "reload") window.location.reload()
    else window.location.replace(state.destination)
  }, [protectedRoute, state.destination])
  const wid = workspacePath(path)
  const sameRoute = state.validatedPath === path
  const mounted = !protectedRoute || (!!state.treeScope && sameRoute)
  const allowed = !protectedRoute || (state.status === "allowed" && sameRoute)
  const login = `${userAppPath(locale).replace(/\/app$/, "/login")}?returnTo=${encodeURIComponent(path)}`
  const home = userAppPath(locale)
  const boundaryError = state.errorCode === "SESSION_CHANGED" ? workspaceT("errors.sessionChanged" as never)
    : state.errorCode === "ROLE_CHANGED" ? workspaceT("errors.roleChanged" as never)
      : state.errorCode === "UNKNOWN" ? workspaceT("errors.connection" as never)
        : state.errorCode ? workspaceT((`errors.${({ NOT_FOUND: "notFound", FORBIDDEN: "forbidden", UNAUTHENTICATED: "unauthenticated", WORKSPACE_RESTRICTED: "workspaceRestricted", EMAIL_VERIFICATION_REQUIRED: "authRequired" } as Record<string, string>)[state.errorCode] ?? "generic"}`) as never)
          : state.error || t("accessHint")
  return <>
    <div key={protectedRoute ? state.treeScope : "public"} hidden={!allowed} inert={!allowed}>
      <UserSessionScope.Provider value={protectedRoute ? state.treeScope || (wid ? cacheScope("user", state.userId, wid) : "") : ""}>
        <DefaultWorkspaceScope userId={protectedRoute && allowed ? state.userId : ""}>{mounted ? children : null}</DefaultWorkspaceScope>
      </UserSessionScope.Provider>
    </div>
    {!allowed && <main className="mx-auto flex min-h-svh max-w-lg flex-col justify-center gap-5 p-8">
      <h1 className="text-2xl font-semibold">{state.status === "checking" ? t("checkingAccess") : t("accessUnavailable")}</h1>
      <p role={state.status === "blocked" ? "alert" : "status"} className="text-sm text-muted-foreground">{boundaryError}</p>
      {state.status === "blocked" && !state.destination && <>
        <Button variant="outline" onClick={validate}>{t("recheck")}</Button>
        <a href={home} className="text-sm underline">{t("backToConsole")}</a>
        <a href={login} className="text-sm underline">{t("signIn")}</a>
      </>}
    </main>}
  </>
}
