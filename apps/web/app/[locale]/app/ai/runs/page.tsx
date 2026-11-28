import { requireUserSession } from "@/lib/session"
import { WorkspaceConsoleEntry } from "@/components/user-console/user-console"

export default async function AIRunsPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  return <WorkspaceConsoleEntry locale={locale} section="ai" target="ai/runs" title="AI 运行" description="选择一个工作空间查看排队、运行、成功、失败和取消状态。" />
}
