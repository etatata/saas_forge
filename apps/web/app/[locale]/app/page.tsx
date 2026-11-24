import { requireUserSession } from "@/lib/session"

export default async function AppHome({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  await requireUserSession(locale)
  return <main className="mx-auto max-w-6xl px-6 py-16"><p className="text-sm text-muted-foreground">{locale}</p><h1 className="mt-2 text-3xl font-semibold">SaaSForge 控制台</h1><p className="mt-3 text-muted-foreground">管理订阅、credits 和 AI 运行。</p></main>
}
