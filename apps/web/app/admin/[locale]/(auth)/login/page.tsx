import type { Metadata } from "next"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"

export const metadata: Metadata = { title: "登录" }

export default async function AdminLoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return (
    <AdminAuthPage locale={locale} title="Admin 登录" description="仅限获授权的平台管理账号，登录需要 MFA 验证码。">
      <AuthPanel domain="admin" locale={locale} />
      <p className="text-xs leading-5 text-muted-foreground">用户工作空间账号无法用于后台登录。</p>
    </AdminAuthPage>
  )
}
