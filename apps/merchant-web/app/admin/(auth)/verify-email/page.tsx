import type { Metadata } from "next"
import { AdminAuthPage } from "@/components/admin/admin-auth-page"
import { AuthPanel } from "@/components/auth/auth-panel"

export const metadata: Metadata = { title: "验证邮箱" }

export default function AdminVerifyEmailPage() {
  return <AdminAuthPage title="验证邮箱"><AuthPanel domain="admin" mode="verify_email" /></AdminAuthPage>
}
