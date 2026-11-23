import { StoryboardEditor } from "@/components/creative/storyboard-editor"

export const metadata = { title: "脚本与分镜 · 店映 AI" }
const taskID = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/

export default async function Page({ params, searchParams }: {
  params: Promise<{ wid: string; pid: string }>
  searchParams: Promise<{ videoTaskId?: string | string[] }>
}) {
  const [{ wid, pid }, { videoTaskId }] = await Promise.all([params, searchParams])
  const task = typeof videoTaskId === "string" && taskID.test(videoTaskId) ? videoTaskId : undefined
  return <StoryboardEditor workspaceId={wid} projectId={pid} videoTaskId={task} />
}
