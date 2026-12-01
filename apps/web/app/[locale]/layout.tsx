import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { supportedLocales, type Locale } from "@/lib/i18n"
import { resolveSiteConfig } from "@/lib/site-config"
import { NextIntlClientProvider } from "next-intl"
import { loadMessages } from "@/i18n/request"

const locales = resolveSiteConfig().locales

function requireLocale(value: string): Locale {
  if (!supportedLocales.includes(value as Locale)) notFound()
  return value as Locale
}

export function generateStaticParams() {
  return locales.map((locale) => ({ locale }))
}

export async function generateMetadata({ params }: { params: Promise<{ locale: string }> }): Promise<Metadata> {
  const requestedLocale = (await params).locale
  const locale = requireLocale(requestedLocale)
  const config = resolveSiteConfig()
  return {
    title: config.brandName,
    description: config.seo.description[locale],
    alternates: {
      canonical: `/${locale}`,
      languages: { "zh-CN": "/zh-CN", "en-US": "/en-US" },
    },
  }
}

export default async function LocaleLayout({
  children,
  params,
}: Readonly<{ children: React.ReactNode; params: Promise<{ locale: string }> }>) {
  const requestedLocale = (await params).locale
  const locale = requireLocale(requestedLocale)
  const messages = await loadMessages(locale)
  return <NextIntlClientProvider locale={locale} messages={messages}>{children}</NextIntlClientProvider>
}
