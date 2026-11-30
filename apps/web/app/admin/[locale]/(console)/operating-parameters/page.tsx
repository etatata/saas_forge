import { adminPageMetadata } from "@/lib/admin-metadata"
import { OperationParametersConsole } from "@/components/admin/operation-parameters-console"
export const generateMetadata = adminPageMetadata("operatingParameters", "operating-parameters")

export default function OperationParametersPage() { return <OperationParametersConsole /> }
