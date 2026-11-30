import type { ConsoleQuery } from "@/lib/user-surface"
import { requireUserSession } from "@/lib/session"
import { DefaultWorkspaceEntry } from "@/components/user-console/default-workspace-entry"

export default async function AIRunsPage({ params, searchParams }: { params: Promise<{ locale: string }>; searchParams: Promise<ConsoleQuery> }) {
  const { locale } = await params
  await requireUserSession(locale, "ai/runs", searchParams)
  return <DefaultWorkspaceEntry locale={locale} section="ai/runs" />
}
