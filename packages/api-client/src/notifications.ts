import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type MerchantNotification = components["schemas"]["MerchantNotification"]
export type MerchantNotificationPage = components["schemas"]["MerchantNotificationPage"]
type MerchantNotificationRead = components["schemas"]["MerchantNotificationRead"]

const inboxPath = (workspaceId: string) => `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/notifications`

export async function listMerchantNotifications(workspaceId: string, cursor: string, signal?: AbortSignal) {
  const query = cursor ? `?${new URLSearchParams({ cursor })}` : ""
  return await siteJSON("merchant", inboxPath(workspaceId) + query, "GET", undefined, {}, signal) as MerchantNotificationPage
}

export async function markMerchantNotificationRead(workspaceId: string, notificationId: string, signal?: AbortSignal) {
  const path = `${inboxPath(workspaceId)}/${encodeURIComponent(notificationId)}/read`
  return await siteJSON("merchant", path, "POST", undefined, {}, signal) as MerchantNotificationRead
}
