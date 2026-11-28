import { WorkspaceAIRunsConsole } from "@/components/user-console/user-console"

export default async function WorkspaceAIRunsPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { locale, wid } = await params
  return <WorkspaceAIRunsConsole locale={locale} workspaceId={wid} />
}
