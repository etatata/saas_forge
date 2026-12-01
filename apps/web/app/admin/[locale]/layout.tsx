import { AdminLocaleProvider } from "@/components/admin/admin-locale-provider"
import { NextIntlClientProvider } from "next-intl"
import { notFound } from "next/navigation"

import { supportedLocales, type Locale } from "@/lib/i18n"
import { adminLocaleMetadata } from "@/lib/admin-metadata"
import { getAdminMessages } from "@/lib/admin-messages"
import { loadMessages } from "@/i18n/request"

function requireAdminLocale(value: string): Locale {
  if (!supportedLocales.includes(value as Locale)) notFound()
  return value as Locale
}

export function generateStaticParams() {
  return supportedLocales.map((locale) => ({ locale }))
}

export async function generateMetadata({ params }: { params: Promise<{ locale: string }> }) {
  return adminLocaleMetadata((await params).locale)
}

export default async function AdminLocaleLayout({
  children,
  params,
}: Readonly<{ children: React.ReactNode; params: Promise<{ locale: string }> }>) {
  const locale = requireAdminLocale((await params).locale)
  const messages = await loadMessages(locale)
  const adminMessages = getAdminMessages(locale)
  return <NextIntlClientProvider locale={locale} messages={{ ...messages, admin: adminMessages }}><AdminLocaleProvider locale={locale}>{children}</AdminLocaleProvider></NextIntlClientProvider>
}
