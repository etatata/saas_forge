import type { Metadata } from "next"
import { AdminOverview } from "@/components/admin/admin-overview"
export const metadata: Metadata = { title: "概览" }
export default function AdminHomePage() { return <AdminOverview /> }
