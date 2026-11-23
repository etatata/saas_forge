import type { Metadata } from "next"
import { ProvidersConsole } from "@/components/admin/providers-console"
export const metadata: Metadata = { title: "AI 供应商" }
export default function ProvidersPage() { return <ProvidersConsole /> }
