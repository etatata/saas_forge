"use client"

import { AdminBoundary } from "@/components/admin/admin-boundary"
import { AdminShell } from "@/components/admin/admin-shell"
import { useAdminLocale } from "@/components/admin/admin-locale-provider"

export default function AdminConsoleLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  const { locale } = useAdminLocale()
  return <AdminBoundary locale={locale}>{session =>
    <AdminShell email={session.email} permissions={session.permissions} locale={locale}>{children}</AdminShell>
  }</AdminBoundary>
}
