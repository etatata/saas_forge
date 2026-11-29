import type { Metadata } from "next"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"

export const metadata: Metadata = { title: "验证邮箱" }

export default async function AdminVerifyEmailPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <AdminAuthPage locale={locale} title="验证邮箱"><AuthPanel domain="admin" locale={locale} mode="verify_email" /></AdminAuthPage>
}
