import { OAuthCallbackHandler } from "@/components/auth/oauth-callback-handler"
import { getTranslations } from "next-intl/server"

export default async function OAuthCallbackPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "auth" })
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-2xl font-semibold">{t("oauthTitle")}</h1><p className="mt-3 text-sm text-muted-foreground">{t("oauthDescription")}</p><div className="mt-8"><OAuthCallbackHandler locale={locale === "en-US" ? "en-US" : "zh-CN"} /></div></main>
}
