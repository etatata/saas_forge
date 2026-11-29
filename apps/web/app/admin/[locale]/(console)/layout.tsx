import { AdminBoundary } from "@/components/admin/admin-boundary"
import { AdminShell } from "@/components/admin/admin-shell"
import { AdminLocaleProvider } from "@/components/admin/admin-locale-provider"

export default async function AdminConsoleLayout({ children, params }: Readonly<{ children: React.ReactNode; params: Promise<{ locale: string }> }>) {
  const { locale } = await params
  return <AdminLocaleProvider locale={locale}><AdminBoundary>{session => <AdminShell email={session.email} permissions={session.permissions} locale={locale}>{children}</AdminShell>}</AdminBoundary></AdminLocaleProvider>
}
