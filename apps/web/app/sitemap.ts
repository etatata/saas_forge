import type { MetadataRoute } from "next"
import { resolvePublishedSiteDesign } from "@/lib/site-design"
import { resolveSiteConfig } from "@/lib/site-config"

export default function sitemap(): MetadataRoute.Sitemap {
  const base = process.env.NEXT_PUBLIC_SITE_URL ?? "http://localhost:3000"
  const siteConfig = resolveSiteConfig()
  return siteConfig.locales.flatMap((locale) => {
    const config = resolvePublishedSiteDesign(locale)
    if (!siteConfig.seo.indexable) return []
    return [
    { url: `${base}/${config.locale}`, changeFrequency: "weekly" as const },
    { url: `${base}/${locale}/pricing`, changeFrequency: "monthly" as const },
    { url: `${base}/${locale}/blog`, changeFrequency: "weekly" as const },
    ]
  })
}
