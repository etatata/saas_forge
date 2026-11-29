import type { Metadata } from "next"
import { CapabilitiesConsole } from "@/components/admin/capabilities-console"
export const metadata: Metadata = { title: "AI 能力" }
export default function CapabilitiesPage() { return <CapabilitiesConsole /> }
