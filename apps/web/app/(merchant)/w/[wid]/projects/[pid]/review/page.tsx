import { WorkReview } from "@/components/creative/work-review"
import { worksReturnURL } from "@/components/creative/work-history-location"

export const metadata = { title: "成片与复核 · 店映 AI" }

export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ wid: string; pid: string }>
  searchParams: Promise<{
    version?: string | string[]
    task?: string | string[]
    revision?: string | string[]
    from?: string | string[]
    worksAfter?: string | string[]
    historyWork?: string | string[]
    historyAfter?: string | string[]
  }>
}) {
  const [{ wid, pid }, { version, task, revision, from, ...location }] = await Promise.all([params, searchParams])
  return (
    <WorkReview
      workspaceId={wid}
      projectId={pid}
      versionId={typeof version === "string" ? version : ""}
      sourceTaskId={typeof task === "string" ? task : ""}
      sourceRevision={typeof revision === "string" ? revision : ""}
      worksReturnPath={from === "works" ? worksReturnURL(wid, location) : undefined}
    />
  )
}
