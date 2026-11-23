import { WorkReviewListPage } from "@/components/creative/work-review-list"
import { workHistoryLocation } from "@/components/creative/work-history-location"

export const metadata = { title: "作品 · 店映 AI" }

export default async function Page({ params, searchParams }: {
  params: Promise<{ wid: string }>
  searchParams: Promise<Record<string, string | string[] | undefined>>
}) {
  const [{ wid }, search] = await Promise.all([params, searchParams])
  return <WorkReviewListPage workspaceId={wid} location={workHistoryLocation(search)} />
}
