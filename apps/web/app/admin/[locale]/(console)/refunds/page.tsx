import { adminPageMetadata } from "@/lib/admin-metadata"
import { RefundsConsole } from "@/components/admin/payment-console"


export const generateMetadata = adminPageMetadata("refunds", "refunds")

export default function Page() { return <RefundsConsole /> }
