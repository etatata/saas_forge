import { notFound } from "next/navigation"

import { supportedLocales, type Locale } from "@/lib/i18n"

function requireAdminLocale(value: string): Locale {
  if (!supportedLocales.includes(value as Locale)) notFound()
  return value as Locale
}

export function generateStaticParams() {
  return supportedLocales.map((locale) => ({ locale }))
}

export default async function AdminLocaleLayout({
  children,
  params,
}: Readonly<{ children: React.ReactNode; params: Promise<{ locale: string }> }>) {
  requireAdminLocale((await params).locale)
  return children
}
