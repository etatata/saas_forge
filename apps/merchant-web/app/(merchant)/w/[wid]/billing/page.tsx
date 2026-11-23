import { BillingUsagePage } from "@/components/billing/billing-usage"

export const metadata = { title: "用量与计费 · 店映 AI" }

export default async function Page({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <BillingUsagePage workspaceId={wid} />
}
