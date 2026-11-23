import { VideoTaskTimelinePage } from "@/components/admin/video-tasks-console"
import { videoTaskFilterQuery, type VideoTaskSearchParams } from "@/components/admin/video-task-filters"

export default async function Page({ params, searchParams }: {
  params: Promise<{ id: string }>
  searchParams: Promise<VideoTaskSearchParams>
}) {
  const [{ id }, query] = await Promise.all([params, searchParams])
  return <VideoTaskTimelinePage id={id} filters={videoTaskFilterQuery(query)} />
}
