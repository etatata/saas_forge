import { requireUserSession } from "@/lib/session"

export default async function BillingPage({ params }: { params: Promise<{ locale: string }> }) { const { locale } = await params; await requireUserSession(locale); return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">订阅与账单</h1><p className="mt-3 text-muted-foreground">查看当前计划、支付状态和发票摘要。</p></main> }
