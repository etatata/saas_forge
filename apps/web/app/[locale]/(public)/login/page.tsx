import { AuthPanel } from "@/components/auth/auth-panel"
import { getTranslations } from "next-intl/server"

export default async function LoginPage({ params, searchParams }: {
  params: Promise<{ locale: string }>
  searchParams: Promise<{ returnTo?: string | string[] }>
}) {
  const [{ locale }, query] = await Promise.all([params, searchParams])
  const returnTo = typeof query.returnTo === "string" ? query.returnTo : undefined
  const t = await getTranslations({ locale, namespace: "auth" })
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{t("signIn")}</h1><p className="mt-3 text-sm text-muted-foreground">{t("signInDescription")}</p><div className="mt-8"><AuthPanel domain="user" locale={locale} returnTo={returnTo} /></div></main>
}
