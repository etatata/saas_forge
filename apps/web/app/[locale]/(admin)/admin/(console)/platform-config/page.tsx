import { adminPageMetadata } from "@/lib/admin-metadata"
import { PlatformConfigConsole } from "@/components/admin/platform-config-console"

export const generateMetadata = adminPageMetadata("platformConfig", "platform-config")

export default async function PlatformConfigPage({searchParams}: {searchParams: Promise<{provider?: string}>}) {
  return <PlatformConfigConsole provider={(await searchParams).provider}/>
}
