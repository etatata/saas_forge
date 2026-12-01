// content_entries kind="blog_post" status="published" locale
import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { contentJsonLd, contentMetadata, type PublicContentEntry } from "@/lib/public-content-metadata"

async function publishedBlogEntry(locale: string, slug: string): Promise<PublicContentEntry | null> {
  const endpoint = process.env.USER_API_ORIGIN
  if (!endpoint) return null
  const response = await fetch(`${endpoint}/api/v1/content/${encodeURIComponent(slug)}?kind=blog_post&locale=${encodeURIComponent(locale)}&status=published`, { cache: "no-store" })
  if (!response.ok) return null
  const entry = await response.json() as PublicContentEntry
  return entry.status === "published" ? entry : null
}

export async function generateMetadata({ params }: { params: Promise<{ locale: string; slug: string }> }): Promise<Metadata> {
  const { locale, slug } = await params
  const entry = await publishedBlogEntry(locale, slug)
  if (!entry) return { robots: { index: false, follow: false } }
  const base = process.env.NEXT_PUBLIC_SITE_URL ?? "http://localhost:3000"
  return contentMetadata({ ...entry, seo: entry.seo ?? {} }, base)
}

export default async function BlogPostPage({ params }: { params: Promise<{ locale: string; slug: string }> }) {
  const { locale, slug } = await params
  const entry = await publishedBlogEntry(locale, slug)
  if (!entry) notFound()
  const seo = entry.seo ?? {}
  const body = typeof entry.body === "object" && entry.body?.markdown ? entry.body.markdown : String(entry.body ?? "")
  const base = process.env.NEXT_PUBLIC_SITE_URL ?? "http://localhost:3000"
  const url = `${base}/${locale}/blog/${slug}`
  return (
    <main className="mx-auto max-w-3xl px-6 py-16">
      <p className="text-sm text-muted-foreground">{locale}</p>
      <h1 className="mt-3 text-4xl font-semibold">{entry.title}</h1>
      <article className="prose mt-8 max-w-none">{body}</article>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(contentJsonLd({ ...entry, seo }, url)) }} />
    </main>
  )
}
