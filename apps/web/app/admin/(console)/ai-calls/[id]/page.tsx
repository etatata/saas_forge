import { AICallDetailPage } from "@/components/admin/ai-call-detail"
import { callListQuery } from "@/components/admin/ai-call-filters"
import { videoTaskFilterQuery, type VideoTaskSearchParams } from "@/components/admin/video-task-filters"

export const metadata = { title: "AI 调用详情" }

export default async function Page({ params, searchParams }: {
  params: Promise<{ id: string }>
  searchParams: Promise<VideoTaskSearchParams>
}) {
  const [{ id }, query] = await Promise.all([params, searchParams])
  const workspace = typeof query.callWorkspaceId === "string" ? query.callWorkspaceId : ""
  const filters = videoTaskFilterQuery(query)
  const callListFilters = query.returnCallList === "1" ? callListQuery(query).toString() : ""
  const costs = new URLSearchParams()
  for (const [source, target] of [["costAsOf", "asOf"], ["costSnapshotId", "snapshotId"], ["costEventId", "eventId"]]) {
    const value = query[source]
    if (typeof value === "string" && value) costs.set(target, value)
  }
  const costContext = costs.toString()
  return <AICallDetailPage key={JSON.stringify([id, workspace, costContext])} attemptId={id} workspaceId={workspace} taskFilters={filters} callListFilters={callListFilters} costContext={costContext} />
}
