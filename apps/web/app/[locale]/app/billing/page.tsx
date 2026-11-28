import { requireUserSession } from "@/lib/session"
import { WorkspaceConsoleEntry } from "@/components/user-console/user-console"

export default async function BillingPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  return <WorkspaceConsoleEntry locale={locale} section="billing" target="billing" title="订阅与账单" description="选择一个工作空间查看当前计划、支付状态和 Credits 用量。" />
}
