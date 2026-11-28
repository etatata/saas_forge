import { MagicLinkForm } from "@/components/auth/magic-link-form"

export default async function MagicLinkPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? "Magic link" : "魔法链接"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "We will email a secure one-time link." : "我们会发送一次性安全登录链接。"}</p><div className="mt-8"><MagicLinkForm locale={isEnglish ? "en-US" : "zh-CN"} /></div></main>
}
