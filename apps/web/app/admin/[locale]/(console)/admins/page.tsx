import { adminPageMetadata } from "@/lib/admin-metadata"
import { AdminsConsole } from "@/components/admin/admins-console"


export const generateMetadata = adminPageMetadata("admins", "admins")

export default function AdminAccountsPage() {
  return <AdminsConsole />
}
