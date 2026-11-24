import { StoryboardShots } from "@/components/creative/storyboard-shots"

export const metadata = { title: "镜头制作 · 店映 AI" }

export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ wid: string; pid: string }>
  searchParams: Promise<{
    task?: string | string[]
    revision?: string | string[]
  }>
}) {
  const [{ wid, pid }, { task, revision }] = await Promise.all([
    params,
    searchParams,
  ])
  return (
    <StoryboardShots
      workspaceId={wid}
      projectId={pid}
      taskId={typeof task === "string" ? task : ""}
      revision={typeof revision === "string" ? revision : ""}
    />
  )
}
