import { adminPageMetadata } from "@/lib/admin-metadata"
import { CreditAdjustmentsConsole } from "@/components/admin/credit-adjustments-console"


export const generateMetadata = adminPageMetadata("creditAdjustments", "credit-adjustments")

export default function Page() { return <CreditAdjustmentsConsole /> }
