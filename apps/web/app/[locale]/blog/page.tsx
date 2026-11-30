// content_entries kind="blog_post" status="published" locale
import { siteConfigForLocale } from "@/lib/site-config"

type PublicContent = { slug: string; title: string; summary?: string; kind: "blog_post"; locale: string; status: "published" }

async function publishedBlogEntries(locale: string): Promise<PublicContent[]> {
  const endpoint = process.env.USER_API_ORIGIN
  if (!endpoint) return []
  const response = await fetch(`${endpoint}/api/v1/content?kind=blog_post&locale=${encodeURIComponent(locale)}&status=published`, { cache: "no-store" })
  if (!response.ok) return []
  return await response.json() as PublicContent[]
}

export default async function BlogPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const config = siteConfigForLocale(locale)
  const isEnglish = config.locale === "en-US"
  const entries = await publishedBlogEntries(locale)
  return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-3xl font-semibold">{isEnglish ? `${config.brandName} blog` : `${config.brandName} 博客`}</h1><div className="mt-8 grid gap-4">{entries.map(entry => <a className="rounded-xl border p-6" key={entry.slug} href={`/${locale}/blog/${entry.slug}`}><h2 className="text-xl font-semibold">{entry.title}</h2><p className="mt-2 text-sm text-muted-foreground">{entry.summary}</p></a>)}</div></main>
}
