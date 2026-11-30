import { adminPageMetadata } from "@/lib/admin-metadata"
import { SiteDesignConsole } from "@/components/admin/site-design-console"


export const generateMetadata = adminPageMetadata("design", "design")

export default function AdminDesignPage() { return <SiteDesignConsole /> }
