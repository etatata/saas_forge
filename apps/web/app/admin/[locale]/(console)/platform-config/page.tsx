import { adminPageMetadata } from "@/lib/admin-metadata"
import { PlatformConfigConsole } from "@/components/admin/platform-config-console"

export const generateMetadata = adminPageMetadata("platformConfig", "platform-config")

export default function PlatformConfigPage() { return <PlatformConfigConsole /> }
