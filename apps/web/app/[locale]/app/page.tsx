import { requireUserSession } from "@/lib/session"
import { WorkspaceConsoleEntry } from "@/components/user-console/user-console"
import { siteConfigForLocale } from "@/lib/site-config"

export default async function AppHome({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  const config = siteConfigForLocale(locale)
  return <WorkspaceConsoleEntry locale={config.locale} section="ai" target="ai" title={`${config.brandName} 控制台`} description="选择一个工作空间管理订阅、Credits 和 AI 运行。" />
}
