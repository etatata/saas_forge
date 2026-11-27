import { JoinWorkspace } from "@/components/auth/join-workspace"

export default async function JoinPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <main className="mx-auto flex min-h-svh max-w-md items-center px-6 py-20"><section className="w-full space-y-6 rounded-xl border bg-card p-8 text-card-foreground"><h1 className="text-2xl font-semibold">加入空间</h1><JoinWorkspace locale={locale} /></section></main>
}
