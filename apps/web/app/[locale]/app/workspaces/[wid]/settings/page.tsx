import { WorkspaceSettings } from "@/components/workspaces/workspace-settings"

export default async function WorkspaceSettingsPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <WorkspaceSettings workspaceId={wid} />
}
