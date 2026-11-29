import { siteConfigForLocale } from "@/lib/site-config"

export default async function BlogPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const config = siteConfigForLocale(locale)
  const isEnglish = config.locale === "en-US"
  return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">{isEnglish ? `${config.brandName} blog` : `${config.brandName} 博客`}</h1><div className="mt-8 rounded-xl border p-6"><p className="text-sm text-muted-foreground">{isEnglish ? "Published content will appear here." : "已发布内容将在这里展示。"}</p></div></main>
}
