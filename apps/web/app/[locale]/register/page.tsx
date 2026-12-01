import { InvitedRegistration } from "@/components/auth/invited-registration"
import { PublicRegistration } from "@/components/auth/public-registration"
import { siteConfigForLocale } from "@/lib/site-config"
import { getTranslations } from "next-intl/server"

export default async function RegisterPage({ params, searchParams }: { params: Promise<{ locale: string }>; searchParams?: Promise<{ token?: string }> }) {
  const { locale } = await params
  const query = searchParams ? await searchParams : {}
  const config = siteConfigForLocale(locale)
  const t = await getTranslations({ locale: config.locale, namespace: "auth" })
  const invited = Boolean(query.token)
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{t("registerTitle", { brandName: config.brandName })}</h1><p className="mt-3 text-sm text-muted-foreground">{invited ? t("invitedDescription") : t("registerDescription")}</p><div className="mt-8">{invited ? <InvitedRegistration locale={config.locale} /> : <PublicRegistration locale={config.locale} />}</div></main>
}
