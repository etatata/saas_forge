import { adminPageMetadata } from "@/lib/admin-metadata"
import { UsersConsole } from "@/components/admin/users-console"


export const generateMetadata = adminPageMetadata("users", "users")

export default function AdminUsersPage() {
  return <UsersConsole />
}
