import { requireUserSession } from "@/lib/session"

export default async function AIPage({ params }: { params: Promise<{ locale: string }> }) { const { locale } = await params; await requireUserSession(locale); return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">AI 能力</h1><p className="mt-3 text-muted-foreground">选择文本、图片、音频或视频能力并提交任务。</p></main> }
