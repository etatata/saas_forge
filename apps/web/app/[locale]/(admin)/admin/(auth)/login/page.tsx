import { adminPageMetadata } from "@/lib/admin-metadata"
import { getTranslations } from "next-intl/server"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"


export const generateMetadata = adminPageMetadata("login", "login")

export default async function AdminLoginPage({ params, searchParams }: { params: Promise<{ locale: string }>; searchParams: Promise<{ returnTo?: string | string[] }> }) {
  const { locale } = await params
  const { returnTo } = await searchParams
  const t = await getTranslations({ locale, namespace: "admin.auth" })
  return (
    <AdminAuthPage locale={locale} title={t("login")} description={t("loginDescription")}>
      <AuthPanel domain="admin" locale={locale} returnTo={typeof returnTo === "string" ? returnTo : undefined} />
      <p className="text-xs leading-5 text-muted-foreground">{t("separateAccount")}</p>
    </AdminAuthPage>
  )
}
