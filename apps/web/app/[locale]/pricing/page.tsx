import { siteConfigForLocale } from "@/lib/site-config"
import { getTranslations } from "next-intl/server"

export default async function PricingPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const config = siteConfigForLocale(locale)
  const t = await getTranslations({ locale: config.locale, namespace: "public" })
  return (
    <main className="mx-auto max-w-6xl px-6 py-16">
      <h1 className="text-3xl font-semibold">{t("pricingTitle")}</h1>
      <div className="mt-8 grid gap-4 md:grid-cols-3">
        {config.plans.map((plan) => <article key={plan.key} className="rounded-xl border p-6"><h2 className="font-medium">{plan.name[config.locale]}</h2><p className="mt-3 text-3xl font-semibold">${plan.monthlyPrice}<span className="text-sm font-normal text-muted-foreground">/mo</span></p><p className="mt-4 text-sm text-muted-foreground">{plan.description[config.locale]}</p></article>)}
      </div>
    </main>
  )
}
