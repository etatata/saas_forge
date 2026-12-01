import { adminPageMetadata } from "@/lib/admin-metadata"
import { CapabilitiesConsole } from "@/components/admin/capabilities-console"
export const generateMetadata = adminPageMetadata("capabilities", "capabilities")

export default function CapabilitiesPage() { return <CapabilitiesConsole /> }
