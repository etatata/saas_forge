import { requireUserSession } from "@/lib/session"
import { WorkspaceConsoleEntry } from "@/components/user-console/user-console"

export default async function AIPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  return <WorkspaceConsoleEntry locale={locale} section="ai" target="ai" title="AI 能力目录" description="选择一个工作空间查看已发布的 AI 能力。" />
}
