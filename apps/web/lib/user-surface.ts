import { resolveLocale } from "./i18n.ts"

export function userAppPath(requestedLocale: string) {
  return `/${resolveLocale(requestedLocale)}/app`
}

export function userWorkspacePath(requestedLocale: string, workspaceId: string, suffix = "") {
  const path = `${userAppPath(requestedLocale)}/workspaces/${encodeURIComponent(workspaceId)}`
  return suffix ? `${path}/${suffix.replace(/^\/+/, "")}` : path
}

export type ConsoleQuery = Record<string, string | string[] | undefined>
export type ConsoleEntrySection = "" | "ai" | "ai/runs" | "credits" | "billing"

export function userConsoleLoginPath(locale: string, section: ConsoleEntrySection, query: ConsoleQuery) {
  const search = new URLSearchParams()
  for (const [name, value] of Object.entries(query)) {
    if (Array.isArray(value)) {
      for (const item of value) search.append(name, item)
    } else if (value !== undefined) {
      search.append(name, value)
    }
  }
  const path = userAppPath(locale) + (section ? "/" + section : "") + (search.size ? "?" + search : "")
  return `/${resolveLocale(locale)}/login?returnTo=${encodeURIComponent(path)}`
}
