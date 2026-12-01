import { adminPageMetadata } from "@/lib/admin-metadata"
import { ModelCostsPage } from "@/components/admin/model-costs"
import type { CallSearchParams } from "@/components/admin/ai-call-filters"


export const generateMetadata = adminPageMetadata("modelCosts", "model-costs")

export default async function Page({ searchParams }: { searchParams: Promise<CallSearchParams> }) {
  const params = await searchParams
  const query = new URLSearchParams()
  for (const name of ["workspaceId", "fromDate", "beforeDate", "timeZone", "purpose", "asOf", "snapshotId", "eventId"]) {
    const value = params[name]
    if (typeof value === "string" && value) query.set(name, value)
  }
  const filters = query.toString()
  return <ModelCostsPage key={filters} filters={filters} />
}
