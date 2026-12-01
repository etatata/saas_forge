import { AuthPanel } from "@/components/auth/auth-panel"
import { getTranslations } from "next-intl/server"

export default async function ResetPasswordPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "auth" })
  return <main className="mx-auto flex min-h-svh max-w-md items-center px-6 py-20"><section className="w-full space-y-6 rounded-xl border bg-card p-8 text-card-foreground"><h1 className="text-2xl font-semibold">{t("resetPasswordTitle")}</h1><AuthPanel domain="user" mode="reset_password" locale={locale} /></section></main>
}
