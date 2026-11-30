// content_entries kind="blog_post documentation" status="published" locale
import type { MetadataRoute } from "next"
import { resolvePublishedSiteDesign } from "@/lib/site-design"
import { resolveSiteConfig } from "@/lib/site-config"
export default async function sitemap():Promise<MetadataRoute.Sitemap>{
 const base=process.env.NEXT_PUBLIC_SITE_URL??"http://localhost:3000"; const siteConfig=resolveSiteConfig(); if(!siteConfig.seo.indexable)return []
 const content_entries = "status=published kind=blog_post documentation"
 const urls=siteConfig.locales.flatMap(locale=>{const config=resolvePublishedSiteDesign(locale);return [{url:`${base}/${config.locale}`,changeFrequency:"weekly" as const},{url:`${base}/${locale}/pricing`,changeFrequency:"monthly" as const},{url:`${base}/${locale}/blog`,changeFrequency:"weekly" as const},{url:`${base}/${locale}/docs`,changeFrequency:"weekly" as const}]})
 return urls
}
