import type { Metadata } from "next"
import { WorkspacesConsole } from "@/components/admin/workspaces-console"

export const metadata: Metadata = { title: "商家空间" }

export default function AdminWorkspacesPage() {
  return <WorkspacesConsole />
}
