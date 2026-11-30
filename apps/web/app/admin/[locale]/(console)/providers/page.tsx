import { adminPageMetadata } from "@/lib/admin-metadata"
import { ProvidersConsole } from "@/components/admin/providers-console"
export const generateMetadata = adminPageMetadata("providers", "providers")

export default function ProvidersPage() { return <ProvidersConsole /> }
