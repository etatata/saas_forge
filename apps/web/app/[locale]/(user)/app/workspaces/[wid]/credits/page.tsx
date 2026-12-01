import { WorkspaceCreditsConsole } from "@/components/user-console/user-console"

export default async function WorkspaceCreditsPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { locale, wid } = await params
  return <WorkspaceCreditsConsole locale={locale} workspaceId={wid} />
}
