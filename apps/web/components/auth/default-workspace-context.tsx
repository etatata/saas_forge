"use client"

import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore, type ReactNode } from "react"
import { useRouter } from "next/navigation"
import { teamAPI } from "../../../../packages/api-client/src/team"
import { AuthError, type AuthSession } from "../../../../packages/api-client/src/auth"
import { authenticatedDestination } from "@/lib/default-workspace-navigation"
import { userAppPath } from "@/lib/user-surface"
import { DefaultWorkspaceStore, emptyDefaultWorkspace } from "../../../../packages/api-client/src/default-workspace"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"
import { onSessionChange } from "../../../../packages/api-client/src/session-events"

const Store = createContext<DefaultWorkspaceStore | null>(null)
type AfterSignIn = (locale: string, returnTo: string | null | undefined, active: () => boolean, session?: AuthSession) => Promise<void>
const AfterSignInContext = createContext<AfterSignIn>(async () => { throw new Error("Missing user session context") })
export function useAfterUserSignIn() { return useContext(AfterSignInContext) }
const VerifiedUser = createContext("")

export function DefaultWorkspaceSession({ children }: { children: ReactNode }) {
  const router = useRouter()
  const [store] = useState(() => new DefaultWorkspaceStore(workspaceAPI))
  useEffect(() => {
    const off = onSessionChange("user", store.clear)
    return () => { off(); store.clear() }
  }, [store])
  const finish = useCallback<AfterSignIn>(async (locale, returnTo, active, authenticated) => {
    const controller = new AbortController()
    const off = onSessionChange("user", () => controller.abort())
    try {
      const destination = await authenticatedDestination(locale, returnTo, async () => {
        const session = authenticated ?? await teamAPI.session(controller.signal)
        controller.signal.throwIfAborted()
        if (!active()) throw new DOMException("Navigation changed", "AbortError")
        if (session.identityDomain !== "user" || !session.userId) throw new AuthError("UNAUTHENTICATED")
        return (await store.resolve(session.userId)).id
      })
      if (active() && !controller.signal.aborted) router.replace(destination)
    } catch (error) {
      // The protected entry rechecks the session and displays the retry control.
      if (active() && !controller.signal.aborted && !(error instanceof DOMException && error.name === "AbortError")) router.replace(userAppPath(locale))
    } finally { off() }
  }, [router, store])
  return <Store.Provider value={store}><AfterSignInContext.Provider value={finish}>{children}</AfterSignInContext.Provider></Store.Provider>
}

export function useDefaultWorkspaceStore() { return useContext(Store) }

export function DefaultWorkspaceScope({ userId, children }: { userId: string; children: ReactNode }) {
  const store = useDefaultWorkspaceStore()
  useEffect(() => {
    if (!userId || !store) return
    const state = store.snapshot()
    if (state.userId !== userId || state.status === "idle") void store.resolve(userId).catch(() => {})
  }, [store, userId])
  return <VerifiedUser.Provider value={userId}>{children}</VerifiedUser.Provider>
}

const subscribeEmpty = () => () => {}
const emptySnapshot = () => emptyDefaultWorkspace
export function useDefaultWorkspace() {
  const store = useDefaultWorkspaceStore()
  const userId = useContext(VerifiedUser)
  const current = useSyncExternalStore(store?.subscribe ?? subscribeEmpty, store?.snapshot ?? emptySnapshot, emptySnapshot)
  const retry = useCallback(() => { if (userId) void store?.resolve(userId).catch(() => {}) }, [store, userId])
  const setDefault = useCallback((id: string, signal?: AbortSignal) => {
    if (!store || !userId || store.snapshot().userId !== userId) return Promise.reject(new Error("User session changed"))
    return store.setDefault(id, signal)
  }, [store, userId])
  const state = current.userId === userId ? current : emptyDefaultWorkspace
  return { status: state.status, workspace: state.workspace, retry, setDefault }
}
