import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type UserNotification = components["schemas"]["UserNotification"]
export type UserNotificationPage = components["schemas"]["UserNotificationPage"]
type UserNotificationRead = components["schemas"]["UserNotificationRead"]

const inboxPath = (workspaceId: string) => `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/notifications`

export async function listUserNotifications(workspaceId: string, cursor: string, signal?: AbortSignal) {
  const query = cursor ? `?${new URLSearchParams({ cursor })}` : ""
  return await siteJSON("user", inboxPath(workspaceId) + query, "GET", undefined, {}, signal) as UserNotificationPage
}

export async function markUserNotificationRead(workspaceId: string, notificationId: string, signal?: AbortSignal) {
  const path = `${inboxPath(workspaceId)}/${encodeURIComponent(notificationId)}/read`
  return await siteJSON("user", path, "POST", undefined, {}, signal) as UserNotificationRead
}
