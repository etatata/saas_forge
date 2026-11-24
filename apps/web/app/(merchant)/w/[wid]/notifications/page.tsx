import { NotificationInbox } from "@/components/notifications/notification-inbox"

export const metadata = { title: "站内通知 · 店映 AI" }

export default async function Page({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <NotificationInbox workspaceId={wid} />
}
