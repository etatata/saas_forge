import { adminPageMetadata } from "@/lib/admin-metadata"
import { getTranslations } from "next-intl/server"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"


export const generateMetadata = adminPageMetadata("reset", "reset-password")

export default async function AdminResetPasswordPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "admin.auth" })
  return <AdminAuthPage locale={locale} title={t("reset")} description={t("resetDescription")}><AuthPanel domain="admin" locale={locale} mode="reset_password" /></AdminAuthPage>
}
