import { adminPageMetadata } from "@/lib/admin-metadata"
import { WorkspacesConsole } from "@/components/admin/workspaces-console"


export const generateMetadata = adminPageMetadata("workspaces", "workspaces")

export default function AdminWorkspacesPage() {
  return <WorkspacesConsole />
}
