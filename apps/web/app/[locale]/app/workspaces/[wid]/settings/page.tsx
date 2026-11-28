import { WorkspaceSettings } from "@/components/workspaces/workspace-settings"

export default async function WorkspaceSettingsPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { wid, locale } = await params
  return <WorkspaceSettings workspaceId={wid} locale={locale} />
}
