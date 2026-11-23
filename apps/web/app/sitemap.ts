import type { MetadataRoute } from "next"

export default function sitemap(): MetadataRoute.Sitemap {
  const base = process.env.NEXT_PUBLIC_SITE_URL ?? "http://localhost:3000"
  return ["zh-CN", "en-US"].flatMap((locale) => [
    { url: `${base}/${locale}`, changeFrequency: "weekly" as const },
    { url: `${base}/${locale}/pricing`, changeFrequency: "monthly" as const },
    { url: `${base}/${locale}/blog`, changeFrequency: "weekly" as const },
  ])
}
