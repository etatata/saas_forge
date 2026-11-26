import type { Metadata } from "next"
import { resolveLandingTemplate, resolveLocale } from "@/lib/landing/templates"
import { publicSiteDesign, resolvePublishedSiteDesign } from "@/lib/site-design"

export async function generateMetadata({ params }: { params: Promise<{ locale: string }> }): Promise<Metadata> {
  const { locale } = await params
  const config = resolvePublishedSiteDesign(locale)
  const template = resolveLandingTemplate(config.templateKey, config.locale)
  return { title: template.seo.title[config.locale], description: template.seo.description[config.locale], alternates: { canonical: `/${config.locale}`, languages: { "zh-CN": "/zh-CN", "en-US": "/en-US" } }, robots: template.seo.indexable ? undefined : { index: false, follow: false } }
}

export default async function LocaleHome({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const config = resolvePublishedSiteDesign(resolveLocale(locale))
  const template = resolveLandingTemplate(config.templateKey, config.locale)
  void publicSiteDesign(config.locale, config)
  return template.render({ locale: config.locale })
}
