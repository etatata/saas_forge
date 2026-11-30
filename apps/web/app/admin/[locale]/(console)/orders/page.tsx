import { adminPageMetadata } from "@/lib/admin-metadata"
import { PaymentOrdersConsole } from "@/components/admin/payment-console"


export const generateMetadata = adminPageMetadata("orders", "orders")

export default function Page() { return <PaymentOrdersConsole /> }
