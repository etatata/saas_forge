import { adminPageMetadata } from "@/lib/admin-metadata"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AdminActivation } from "@/components/admin/admin-activation"


export const generateMetadata = adminPageMetadata("activate", "activate")

export default async function AdminActivatePage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const copy = adminAuthMessages(locale)
  return (
    <AdminAuthPage locale={locale} title={copy.activate} description={copy.activateDescription}>
      <AdminActivation locale={locale} />
    </AdminAuthPage>
  )
}
