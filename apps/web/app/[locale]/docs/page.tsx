// content_entries kind="documentation" status="published" locale
import { siteConfigForLocale } from "@/lib/site-config"

type PublicDocument = { slug: string; title: string; kind: "documentation"; locale: string; status: "published" }
async function publishedDocuments(locale: string): Promise<PublicDocument[]> {
  const endpoint = process.env.USER_API_ORIGIN
  if (!endpoint) return []
  const response = await fetch(`${endpoint}/api/v1/content?kind=documentation&locale=${encodeURIComponent(locale)}&status=published`, { cache: "no-store" })
  if (!response.ok) return []
  return await response.json() as PublicDocument[]
}

export default async function DocsPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const config = siteConfigForLocale(locale)
  const isEnglish = config.locale === "en-US"
  const entries = await publishedDocuments(locale)
  return <main className="mx-auto max-w-4xl px-6 py-16"><p className="text-sm text-muted-foreground">{config.locale}</p><h1 className="mt-2 text-3xl font-semibold">{isEnglish ? "Documentation" : "产品文档"}</h1><p className="mt-4 text-muted-foreground">{isEnglish ? `Learn how to configure and run ${config.brandName}.` : `了解如何配置和运行 ${config.brandName}。`}</p><div className="mt-8 grid gap-3">{entries.map(entry => <a className="rounded-xl border p-5" key={entry.slug} href={`/${locale}/docs/${entry.slug}`}>{entry.title}</a>)}</div></main>
}
