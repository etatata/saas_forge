import type { MetadataRoute } from "next"
import { resolveLandingTemplate } from "@/lib/landing/templates"
import { resolvePublishedSiteDesign } from "@/lib/site-design"

export default function sitemap(): MetadataRoute.Sitemap {
  const base = process.env.NEXT_PUBLIC_SITE_URL ?? "http://localhost:3000"
  return ["zh-CN", "en-US"].flatMap((locale) => {
    const config = resolvePublishedSiteDesign(locale)
    const template = resolveLandingTemplate(config.templateKey, config.locale)
    if (!template.seo.indexable) return []
    return [
    { url: `${base}/${config.locale}`, changeFrequency: "weekly" as const },
    { url: `${base}/${locale}/pricing`, changeFrequency: "monthly" as const },
    { url: `${base}/${locale}/blog`, changeFrequency: "weekly" as const },
    ]
  })
}
