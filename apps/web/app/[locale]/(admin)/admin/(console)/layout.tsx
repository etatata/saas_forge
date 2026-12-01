"use client"

import { AdminBoundary } from "@/components/admin/admin-boundary"
import { AdminShell } from "@/components/admin/admin-shell"
import { useLocale } from "next-intl"

export default function AdminConsoleLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  const locale = useLocale()
  return <AdminBoundary locale={locale}>{session =>
    <AdminShell email={session.email} permissions={session.permissions} locale={locale}>{children}</AdminShell>
  }</AdminBoundary>
}
