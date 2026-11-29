import type { Metadata } from "next"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AdminActivation } from "@/components/admin/admin-activation"

export const metadata: Metadata = { title: "激活账号" }

export default async function AdminActivatePage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return (
    <AdminAuthPage locale={locale} title="激活 admin 账号" description="设置登录密码并绑定 MFA 验证器后即可登录运营后台。">
      <AdminActivation locale={locale} />
    </AdminAuthPage>
  )
}
