import { redirect } from "next/navigation"

export default async function LegacyWorkspaceBillingPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  redirect(`/zh-CN/app/workspaces/${encodeURIComponent(wid)}/billing`)
}
