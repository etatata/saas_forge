import { adminPageMetadata } from "@/lib/admin-metadata"
import { getTranslations } from "next-intl/server"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AdminActivation } from "@/components/admin/admin-activation"


export const generateMetadata = adminPageMetadata("activate", "activate")

export default async function AdminActivatePage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const t = await getTranslations({ locale, namespace: "admin.auth" })
  return (
    <AdminAuthPage locale={locale} title={t("activate")} description={t("activateDescription")}>
      <AdminActivation locale={locale} />
    </AdminAuthPage>
  )
}
