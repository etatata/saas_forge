import { NotificationInbox } from "@/components/notifications/notification-inbox"

export default async function WorkspaceNotificationsPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <NotificationInbox workspaceId={wid} />
}
