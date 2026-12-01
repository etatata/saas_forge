import { MagicLinkForm } from "@/components/auth/magic-link-form"
import { getTranslations } from "next-intl/server"

export default async function MagicLinkPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "auth" })
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{t("magicLinkTitle")}</h1><p className="mt-3 text-sm text-muted-foreground">{t("magicLinkDescription")}</p><div className="mt-8"><MagicLinkForm locale={locale === "en-US" ? "en-US" : "zh-CN"} /></div></main>
}
