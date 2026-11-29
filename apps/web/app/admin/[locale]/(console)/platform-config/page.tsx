import type { Metadata } from "next"
import { PlatformConfigConsole } from "@/components/admin/platform-config-console"

export const metadata: Metadata = { title: "平台配置" }
export default function PlatformConfigPage() { return <PlatformConfigConsole /> }
