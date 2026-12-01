import { TeamSettings } from "@/components/workspaces/team-settings"

export default async function WorkspaceTeamPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { wid, locale } = await params
  return <TeamSettings workspaceId={wid} locale={locale} />
}
