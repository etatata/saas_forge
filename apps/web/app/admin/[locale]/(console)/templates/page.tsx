import { adminPageMetadata } from "@/lib/admin-metadata"
import { ContentConsole } from "@/components/admin/content-console"
export const generateMetadata = adminPageMetadata("templates", "templates")

export default function TemplatesPage() { return <ContentConsole kind="templates" /> }
