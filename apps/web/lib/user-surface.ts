import { resolveLocale } from "./i18n.ts"

export function userAppPath(requestedLocale: string) {
  return `/${resolveLocale(requestedLocale)}/app`
}

export function userWorkspacePath(requestedLocale: string, workspaceId: string, suffix = "") {
  const path = `${userAppPath(requestedLocale)}/workspaces/${encodeURIComponent(workspaceId)}`
  return suffix ? `${path}/${suffix.replace(/^\/+/, "")}` : path
}
