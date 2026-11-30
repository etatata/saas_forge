"use client"

import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore, type ReactNode } from "react"
import { DefaultWorkspaceStore, emptyDefaultWorkspace } from "../../../../packages/api-client/src/default-workspace"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"
import { onSessionChange } from "../../../../packages/api-client/src/session-events"

const Store = createContext<DefaultWorkspaceStore | null>(null)
const VerifiedUser = createContext("")

export function DefaultWorkspaceSession({ children }: { children: ReactNode }) {
  const [store] = useState(() => new DefaultWorkspaceStore(workspaceAPI))
  useEffect(() => {
    const off = onSessionChange("user", store.clear)
    return () => { off(); store.clear() }
  }, [store])
  return <Store.Provider value={store}>{children}</Store.Provider>
}

export function useDefaultWorkspaceStore() { return useContext(Store) }

export function DefaultWorkspaceScope({ userId, children }: { userId: string; children: ReactNode }) {
  const store = useDefaultWorkspaceStore()
  useEffect(() => {
    if (userId) void store?.resolve(userId).catch(() => {})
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
