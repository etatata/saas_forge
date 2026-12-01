import type { Metadata } from "next"
import { resolveLandingTemplate, resolveLocale } from "@/lib/landing/templates"
import { resolveSiteConfig } from "@/lib/site-config"
import { publicSiteDesign, resolvePublishedSiteDesign } from "@/lib/site-design"
import { getTranslations } from "next-intl/server"

export async function generateMetadata({ params }: { params: Promise<{ locale: string }> }): Promise<Metadata> {
  const { locale } = await params
  const design = resolvePublishedSiteDesign(locale)
  const siteConfig = resolveSiteConfig()
  return { title: siteConfig.seo.title[design.locale], description: siteConfig.seo.description[design.locale], alternates: { canonical: `/${design.locale}`, languages: { "zh-CN": "/zh-CN", "en-US": "/en-US" } }, robots: siteConfig.seo.indexable ? undefined : { index: false, follow: false } }
}

export default async function LocaleHome({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const design = resolvePublishedSiteDesign(resolveLocale(locale))
  const siteConfig = resolveSiteConfig()
  const template = resolveLandingTemplate(design.templateKey, design.locale)
  const t = await getTranslations({ locale: design.locale, namespace: "public.landing" })
  void publicSiteDesign(design.locale, design)
  return template.render({ locale: design.locale, config: siteConfig, copy: { items: t.raw("items") as string[], headline: t("headline"), start: t("start"), pricing: t("pricing") } })
}
