import { VideoTasksPage } from "@/components/admin/video-tasks-console"
import { videoTaskFilterQuery, type VideoTaskSearchParams } from "@/components/admin/video-task-filters"

export default async function Page({ searchParams }: { searchParams: Promise<VideoTaskSearchParams> }) {
  const filters = videoTaskFilterQuery(await searchParams)
  return <VideoTasksPage key={filters} filters={filters} />
}
