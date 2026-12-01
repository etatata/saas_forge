import { adminPageMetadata } from "@/lib/admin-metadata"
import { AdminOverview } from "@/components/admin/admin-overview"
export const generateMetadata = adminPageMetadata("overview", "")

export default function AdminHomePage() { return <AdminOverview /> }
