import { adminPageMetadata } from "@/lib/admin-metadata"
import { getTranslations } from "next-intl/server"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"


export const generateMetadata = adminPageMetadata("verify", "verify-email")

export default async function AdminVerifyEmailPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "admin.auth" })
  return <AdminAuthPage locale={locale} title={t("verify")}><AuthPanel domain="admin" locale={locale} mode="verify_email" /></AdminAuthPage>
}
