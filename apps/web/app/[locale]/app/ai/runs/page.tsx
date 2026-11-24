import { requireUserSession } from "@/lib/session"

export default async function AIRunsPage({ params }: { params: Promise<{ locale: string }> }) { const { locale } = await params; await requireUserSession(locale); return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">AI 运行</h1><p className="mt-3 text-muted-foreground">查看排队、运行、成功、失败和取消状态。</p></main> }
