import type { Metadata } from "next"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"

export const metadata: Metadata = { title: "重设密码" }

export default async function AdminResetPasswordPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <AdminAuthPage locale={locale} title="重设密码" description="重设后旧会话全部撤销，登录仍需 MFA 验证码。"><AuthPanel domain="admin" locale={locale} mode="reset_password" /></AdminAuthPage>
}
