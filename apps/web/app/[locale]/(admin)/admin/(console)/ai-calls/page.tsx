import { adminPageMetadata } from "@/lib/admin-metadata"
import { AICallsPage } from "@/components/admin/ai-call-list"
import { callListQuery, type CallSearchParams } from "@/components/admin/ai-call-filters"


export const generateMetadata = adminPageMetadata("aiCalls", "ai-calls")

export default async function Page({ searchParams }: { searchParams: Promise<CallSearchParams> }) {
  const query = callListQuery(await searchParams)
  if (!query.has("fromDate") && !query.has("beforeDate")) {
    const today = new Date().toISOString().slice(0, 10)
    const date = new Date(`${today}T00:00:00Z`)
    date.setUTCDate(date.getUTCDate() - 6)
    query.set("fromDate", date.toISOString().slice(0, 10))
    date.setUTCDate(date.getUTCDate() + 7)
    query.set("beforeDate", date.toISOString().slice(0, 10))
  }
  if (!query.has("timeZone")) query.set("timeZone", "UTC")
  const filters = query.toString()
  return <AICallsPage key={filters} filters={filters} />
}
