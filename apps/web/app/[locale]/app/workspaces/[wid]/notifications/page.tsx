import { NotificationInbox } from "@/components/notifications/notification-inbox"

export default async function WorkspaceNotificationsPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { wid, locale } = await params
  return <NotificationInbox workspaceId={wid} locale={locale} />
}
