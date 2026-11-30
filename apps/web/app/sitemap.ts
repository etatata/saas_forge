// content_entries kind="blog_post documentation" status="published" locale
import type { MetadataRoute } from "next"
import { resolvePublishedSiteDesign } from "@/lib/site-design"
import { resolveSiteConfig } from "@/lib/site-config"
export default async function sitemap():Promise<MetadataRoute.Sitemap>{
 const base=process.env.NEXT_PUBLIC_SITE_URL??"http://localhost:3000"; const siteConfig=resolveSiteConfig(); if(!siteConfig.seo.indexable)return []
 const content_entries = "status=published kind=blog_post documentation"
 const entriesByLocale = await Promise.all(siteConfig.locales.map(async locale => { const endpoint=process.env.USER_API_ORIGIN; if(!endpoint)return {locale,entries:[] as any[]}; const responses=await Promise.all(["blog_post","documentation"].map(kind=>fetch(`${endpoint}/api/v1/content?kind=${kind}&locale=${encodeURIComponent(locale)}&status=published`,{cache:"no-store"}))); const entries:any[]=[]; for(const response of responses){if(response.ok)entries.push(...await response.json())}; return {locale,entries} }))
 const urls=entriesByLocale.flatMap(({locale,entries})=>{const config=resolvePublishedSiteDesign(locale);const contentUrls=entries.map(entry=>({url:`${base}/${locale}/${entry.kind==="blog_post"?"blog":"docs"}/${entry.slug}`,changeFrequency:"weekly" as const}));return [{url:`${base}/${config.locale}`,changeFrequency:"weekly" as const},{url:`${base}/${locale}/pricing`,changeFrequency:"monthly" as const},{url:`${base}/${locale}/blog`,changeFrequency:"weekly" as const},{url:`${base}/${locale}/docs`,changeFrequency:"weekly" as const},...contentUrls]})
 return urls
}
