import { adminPageMetadata } from "@/lib/admin-metadata"
import { ContentConsole } from "@/components/admin/content-console"
export const generateMetadata = adminPageMetadata("exploreContent", "explore-content")

export default function ExploreContentPage() { return <ContentConsole kind="explore" /> }
