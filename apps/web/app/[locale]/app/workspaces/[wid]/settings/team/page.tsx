import { TeamSettings } from "@/components/workspaces/team-settings"

export default async function WorkspaceTeamPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <TeamSettings workspaceId={wid} />
}
