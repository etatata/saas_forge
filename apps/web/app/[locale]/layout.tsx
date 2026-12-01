import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import Link from "next/link"
import { supportedLocales, type Locale } from "@/lib/i18n"
import { resolveSiteConfig } from "@/lib/site-config"
import { DefaultWorkspaceSession } from "@/components/auth/default-workspace-context"
import { LocaleSwitcher } from "@/components/locale-switcher"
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
  const config = resolveSiteConfig()
  const isEnglish = locale === "en-US"
  const messages = await loadMessages(locale)
  return (
    <NextIntlClientProvider locale={locale} messages={messages}>
      <div className="min-h-svh bg-background text-foreground">
      <header className="border-b">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-4 sm:px-6">
          <Link href={`/${locale}`} className="font-semibold tracking-tight">{config.brandName}</Link>
          <nav aria-label={isEnglish ? "Site navigation" : "站点导航"} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-muted-foreground">
            <Link href={`/${locale}/pricing`}>{isEnglish ? "Pricing" : "定价"}</Link>
            <Link href={`/${locale}/blog`}>{isEnglish ? "Blog" : "博客"}</Link>
            <Link href={`/${locale}/docs`}>{isEnglish ? "Docs" : "文档"}</Link>
            <Link href={`/${locale}/app`}>{isEnglish ? "Dashboard" : "控制台"}</Link>
            <Link href={`/${locale}/login`}>{isEnglish ? "Sign in" : "登录"}</Link>
          </nav>
          <Suspense fallback={null}>
            <LocaleSwitcher locale={locale} enabledLocales={locales} />
          </Suspense>
        </div>
      </header>
      <DefaultWorkspaceSession>{children}</DefaultWorkspaceSession>
      </div>
    </NextIntlClientProvider>
  )
}
