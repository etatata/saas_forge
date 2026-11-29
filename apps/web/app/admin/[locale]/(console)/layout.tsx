"use client"
import { AdminBoundary } from "@/components/admin/admin-boundary"
import { AdminShell } from "@/components/admin/admin-shell"

export default function AdminConsoleLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <AdminBoundary>{session => <AdminShell email={session.email} permissions={session.permissions}>{children}</AdminShell>}</AdminBoundary>
}
