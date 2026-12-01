import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { Link } from "@/i18n/navigation"
import { supportedLocales, type Locale } from "@/lib/i18n"
import { resolveSiteConfig } from "@/lib/site-config"
import { DefaultWorkspaceSession } from "@/components/auth/default-workspace-context"
import { LocaleSwitcher } from "@/components/locale-switcher"
import { NextIntlClientProvider } from "next-intl"
import { loadMessages } from "@/i18n/request"
import { getTranslations } from "next-intl/server"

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
  const t = await getTranslations({ locale, namespace: "public.navigation" })
  const messages = await loadMessages(locale)
  return (
    <NextIntlClientProvider locale={locale} messages={messages}>
      <div className="min-h-svh bg-background text-foreground">
      <header className="border-b">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-4 sm:px-6">
          <Link locale={locale} href="/" className="font-semibold tracking-tight">{config.brandName}</Link>
          <nav aria-label={t("ariaLabel")} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-muted-foreground">
            <Link locale={locale} href="/pricing">{t("pricing")}</Link>
            <Link locale={locale} href="/blog">{t("blog")}</Link>
            <Link locale={locale} href="/docs">{t("docs")}</Link>
            <Link locale={locale} href="/app">{t("dashboard")}</Link>
            <Link locale={locale} href="/login">{t("signIn")}</Link>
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
