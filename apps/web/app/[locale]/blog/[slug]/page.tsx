// content_entries kind="blog_post" status="published" locale
import { notFound } from "next/navigation"
import type { Metadata } from "next"
async function publishedBlogEntry(locale: string, slug: string) {
 const endpoint=process.env.USER_API_ORIGIN; if(!endpoint) return null
 const response=await fetch(`${endpoint}/api/v1/content/${encodeURIComponent(slug)}?kind=blog_post&locale=${encodeURIComponent(locale)}&status=published`,{cache:"no-store"})
 return response.ok ? await response.json() : null
}
export async function generateMetadata({params}:{params:Promise<{locale:string;slug:string}>}):Promise<Metadata>{
 const { locale, slug } = await params; const entry=await publishedBlogEntry(locale,slug); if(!entry)return {robots:{index:false,follow:false}}
 const base=process.env.NEXT_PUBLIC_SITE_URL??"http://localhost:3000"
 return {title:entry.title,description:entry.description,alternates:{canonical:`${base}/${locale}/blog/${slug}`,languages:{"zh-CN":`${base}/zh-CN/blog/${slug}`,"en-US":`${base}/en-US/blog/${slug}`}},openGraph:{title:entry.title,description:entry.description,url:`${base}/${locale}/blog/${slug}`}}
}
export default async function BlogPostPage({params}:{params:Promise<{locale:string;slug:string}>}){
 const { locale, slug } = await params; const entry=await publishedBlogEntry(locale,slug); if(!entry)notFound()
 const body = typeof entry.body === "object" && entry.body?.markdown ? entry.body.markdown : String(entry.body ?? "")
 return <main className="mx-auto max-w-3xl px-6 py-16"><p className="text-sm text-muted-foreground">{locale}</p><h1 className="mt-3 text-4xl font-semibold">{entry.title}</h1><article className="prose mt-8 max-w-none">{body}</article><script type="application/ld+json" dangerouslySetInnerHTML={{__html:JSON.stringify({"@context":"https://schema.org","@type":"Article",headline:entry.title})}} /></main>
}
