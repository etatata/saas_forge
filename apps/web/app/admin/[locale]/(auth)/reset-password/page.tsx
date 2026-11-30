import { adminPageMetadata } from "@/lib/admin-metadata"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"


export const generateMetadata = adminPageMetadata("reset", "reset-password")

export default async function AdminResetPasswordPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const copy = adminAuthMessages(locale)
  return <AdminAuthPage locale={locale} title={copy.reset} description={copy.resetDescription}><AuthPanel domain="admin" locale={locale} mode="reset_password" /></AdminAuthPage>
}
