import { BillingUsagePage } from "@/components/billing/billing-usage"

export default async function WorkspaceBillingPage({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <BillingUsagePage workspaceId={wid} />
}
