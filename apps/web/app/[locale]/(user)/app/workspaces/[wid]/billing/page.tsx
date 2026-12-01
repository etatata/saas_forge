import { BillingUsagePage } from "@/components/billing/billing-usage"

export default async function WorkspaceBillingPage({ params }: { params: Promise<{ locale: string; wid: string }> }) {
  const { wid, locale } = await params
  return <BillingUsagePage workspaceId={wid} locale={locale} />
}
