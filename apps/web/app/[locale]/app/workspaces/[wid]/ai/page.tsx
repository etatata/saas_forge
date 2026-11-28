import { WorkspaceCatalogConsole } from "@/components/user-console/user-console"

export default async function WorkspaceAIPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { locale, wid } = await params
  return <WorkspaceCatalogConsole locale={locale} workspaceId={wid} />
}
