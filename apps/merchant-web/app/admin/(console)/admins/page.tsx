import type { Metadata } from "next"
import { AdminsConsole } from "@/components/admin/admins-console"

export const metadata: Metadata = { title: "admin 账号" }

export default function AdminAccountsPage() {
  return <AdminsConsole />
}
