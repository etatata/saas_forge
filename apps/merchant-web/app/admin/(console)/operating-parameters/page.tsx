import type { Metadata } from "next"
import { OperationParametersConsole } from "@/components/admin/operation-parameters-console"
export const metadata: Metadata = { title: "运营参数" }
export default function OperationParametersPage() { return <OperationParametersConsole /> }
