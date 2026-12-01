import type { Metadata } from "next"

export type PublicContentEntry = {
  kind: "blog_post" | "documentation"
  locale: string
  slug: string
  title: string
  body?: { markdown?: string } | string | null
  seo?: Record<string, unknown> | null
  summary?: string
  status: "published" | "archived" | string
}

function text(value: unknown, fallback: string) {
  return typeof value === "string" && value.trim() !== "" ? value.trim() : fallback
}

export function contentSummary(entry: PublicContentEntry) {
  const seo = entry.seo ?? {}
  const body = typeof entry.body === "object" && entry.body?.markdown ? entry.body.markdown : ""
  return text(seo.description, text(entry.summary, body.slice(0, 180)))
}

export function contentJsonLd(entry: PublicContentEntry, url: string) {
  const seo = entry.seo ?? {}
  const description = contentSummary(entry)
  const data: Record<string, unknown> = {
    "@context": "https://schema.org",
    "@type": entry.kind === "blog_post" ? "Article" : "TechArticle",
    headline: entry.title,
    description,
    inLanguage: entry.locale,
    url,
  }
  if (typeof seo.ogImage === "string" && seo.ogImage.trim() !== "") data.image = seo.ogImage
  return data
}

export function contentMetadata(entry: PublicContentEntry, base: string): Metadata {
  const seo = entry.seo ?? {}
  const description = contentSummary(entry)
  const section = entry.kind === "blog_post" ? "blog" : "docs"
  const url = `${base}/${entry.locale}/${section}/${entry.slug}`
  const title = text(seo.title, entry.title)
  const ogTitle = text(seo.ogTitle, title)
  const ogDescription = text(seo.ogDescription, description)
  const metadata: Metadata = {
    title,
    description,
    alternates: {
      canonical: url,
      languages: {
        "zh-CN": `${base}/zh-CN/${section}/${entry.slug}`,
        "en-US": `${base}/en-US/${section}/${entry.slug}`,
      },
    },
    openGraph: { title: ogTitle, description: ogDescription, url, locale: entry.locale },
  }
  if (typeof seo.ogImage === "string" && seo.ogImage.trim() !== "") {
    metadata.openGraph = { ...metadata.openGraph, images: [seo.ogImage] }
  }
  return metadata
}
