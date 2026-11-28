import { requireUserSession } from "@/lib/session"
import { WorkspaceConsoleEntry } from "@/components/user-console/user-console"

export default async function CreditsPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  return <WorkspaceConsoleEntry locale={locale} section="credits" target="credits" title="Credits" description="选择一个工作空间查看余额和 Credits 流水。" />
}
