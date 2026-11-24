import { requireUserSession } from "@/lib/session"

export default async function CreditsPage({ params }: { params: Promise<{ locale: string }> }) { const { locale } = await params; await requireUserSession(locale); return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">Credits</h1><p className="mt-3 text-muted-foreground">查看余额、追加账本和 AI 消耗预占。</p></main> }
