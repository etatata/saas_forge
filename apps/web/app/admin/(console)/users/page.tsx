import type { Metadata } from "next"
import { UsersConsole } from "@/components/admin/users-console"

export const metadata: Metadata = { title: "用户账号" }

export default function AdminUsersPage() {
  return <UsersConsole />
}
