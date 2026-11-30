import { adminPageMetadata } from "@/lib/admin-metadata"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"


export const generateMetadata = adminPageMetadata("verify", "verify-email")

export default async function AdminVerifyEmailPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const copy = adminAuthMessages(locale)
  return <AdminAuthPage locale={locale} title={copy.verify}><AuthPanel domain="admin" locale={locale} mode="verify_email" /></AdminAuthPage>
}
