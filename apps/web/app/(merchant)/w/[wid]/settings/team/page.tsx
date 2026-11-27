import { redirect } from "next/navigation"

export default async function LegacyWorkspaceTeamPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  redirect(`/zh-CN/app/workspaces/${encodeURIComponent(wid)}/settings/team`)
}
