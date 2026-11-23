import { TicketsConsole } from "@/components/admin/tickets-console"

export const metadata = { title: "工单" }

export default async function Page({ searchParams }: {
  searchParams: Promise<{ workspaceId?: string | string[]; taskId?: string | string[]; failureRevision?: string | string[] }>
}) {
  const { workspaceId, taskId, failureRevision } = await searchParams
  const workspace = typeof workspaceId === "string" ? workspaceId : ""
  const task = typeof taskId === "string" ? taskId : ""
  const revision = typeof failureRevision === "string" ? failureRevision : ""
  return <TicketsConsole key={JSON.stringify([workspace, task, revision])} workspaceId={workspace} taskId={task} failureRevision={revision} />
}
