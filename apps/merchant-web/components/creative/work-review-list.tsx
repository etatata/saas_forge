"use client"

import { useEffect, useState } from "react"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button, buttonVariants } from "@/components/ui/button"
import { useMerchantSessionScope } from "@/components/auth/merchant-session-context"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { listWorkReviews, listWorkVersionHistory, readWorkPackage, workPackageItem, WorkPackageFactsConfirmationError, type WorkPackageInput, type WorkReviewList, type WorkReviewVersion, type WorkVersionHistory } from "../../../../packages/api-client/src/works"
import { formatInspectionRange } from "./work-inspection-coverage"
import { WorkReviewAxes } from "./work-review-axes"
import type { workHistoryLocation } from "./work-history-location"
import { workTaskLabel } from "./work-review-label"

type ReadState =
  | { kind: "loading" }
  | { kind: "loaded"; list: WorkReviewList }
  | { kind: "error"; accessLost: boolean }

type HistoryLocation = ReturnType<typeof workHistoryLocation>

export function WorkReviewListPage({ workspaceId, location }: { workspaceId: string; location: HistoryLocation }) {
  const scope = useMerchantSessionScope()
  return <WorkReviewListContent key={JSON.stringify([scope, workspaceId, location])} workspaceId={workspaceId} scope={scope} location={location} />
}

function WorkReviewListContent({ workspaceId, scope, location }: { workspaceId: string; scope: string; location: HistoryLocation }) {
  const [read, setRead] = useState<ReadState>({ kind: "loading" })
  const [page, setPage] = useState({ after: location.worksAfter, request: 0 })
  const [packageSelection, setPackageSelection] = useState<{ projectId: string; items: WorkPackageInput["items"] }>({ projectId: "", items: [] })

  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void listWorkReviews(workspaceId, page.after, controller.signal).then(list => {
      if (!controller.signal.aborted) setRead({ kind: "loaded", list })
    }).catch(error => {
      if (controller.signal.aborted) return
      setRead({ kind: "error", accessLost: creativeAccessLost(error) })
      notifyCreativeSessionLoss(error)
    })
    return () => controller.abort()
  }, [scope, workspaceId, page])

  function load(after: string) {
    setRead({ kind: "loading" })
    setPackageSelection({ projectId: "", items: [] })
    setPage(current => ({ after, request: current.request + 1 }))
  }

  function togglePackageItem(projectId: string, item: WorkPackageInput["items"][number]) {
    setPackageSelection(current => {
      if (current.projectId !== "" && current.projectId !== projectId) return { projectId, items: [item] }
      return {
        projectId,
        items: current.items.some(selected => selected.workVersionId === item.workVersionId)
          ? current.items.filter(selected => selected.workVersionId !== item.workVersionId)
          : [...current.items, item],
      }
    })
  }

  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar workspaceId={workspaceId} section="works" />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <h1 className="text-3xl font-semibold tracking-tight">作品</h1>
        {read.kind === "loading" && <p role="status">正在读取作品…</p>}
        {read.kind === "error" && (
          <div role="alert" className="space-y-3 text-sm">
            <p className="text-destructive">{read.accessLost ? "当前会话无法读取此空间的作品。" : "暂时无法读取作品。"}</p>
            {!read.accessLost && <Button variant="outline" onClick={() => load(page.after)}>重试</Button>}
          </div>
        )}
        {read.kind === "loaded" && (
          <>
            {read.list.items.length === 0 && <p className="text-sm text-muted-foreground">暂无可查看的作品。</p>}
            <WorkPackageActions workspaceId={workspaceId} projectId={packageSelection.projectId} selection={packageSelection.items} />
            <ul className="grid gap-3" aria-label="单片作品">
              {read.list.items.map(item => <WorkEntry key={item.workId} item={item} workspaceId={workspaceId} worksAfter={page.after}
                selectedWorkVersionIds={new Set(packageSelection.items.map(selected => selected.workVersionId))}
                onTogglePackageItem={togglePackageItem}
                historyAfter={page.after === location.worksAfter && location.historyWork === item.workId ? location.historyAfter : undefined} />)}
            </ul>
            {(page.after || read.list.nextCursor) && (
              <div className="flex flex-wrap gap-2">
                {page.after && <Button variant="outline" onClick={() => load("")}>返回第一页</Button>}
                {read.list.nextCursor && <Button variant="outline" onClick={() => load(read.list.nextCursor ?? "")}>下一页</Button>}
              </div>
            )}
          </>
        )}
      </main>
    </div>
  )
}

function WorkEntry({ item, workspaceId, worksAfter, selectedWorkVersionIds, onTogglePackageItem, historyAfter }: {
  item: WorkReviewList["items"][number]; workspaceId: string; worksAfter: string
  selectedWorkVersionIds: ReadonlySet<string>
  onTogglePackageItem: (projectId: string, item: WorkPackageInput["items"][number]) => void
  historyAfter?: string
}) {
  const { projectId, projectName, requestId, taskId, review, reviewWindow, latest, sample } = item
  const [showHistory, setShowHistory] = useState(historyAfter !== undefined)
  const projectPath = `/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}`

  function reviewURL(work: WorkReviewVersion, after?: string) {
    const query = new URLSearchParams({ version: work.workVersionId, task: taskId, from: "works" })
    if (worksAfter) query.set("worksAfter", worksAfter)
    if (after !== undefined) {
      query.set("historyWork", item.workId)
      if (after) query.set("historyAfter", after)
    }
    return `${projectPath}/review?${query}`
  }

  return (
    <li className="space-y-4 rounded-xl border px-5 py-4">
      <header className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="min-w-0">
          <h2 className="break-words font-semibold">{projectName}</h2>
          <p className="mt-1 text-sm text-muted-foreground">请求 {requestId.slice(0, 8)} · 任务 {taskId.slice(0, 8)} · {workTaskLabel(item)}</p>
        </div>
        <a href={`${projectPath}/storyboard`} className="text-sm text-primary underline" aria-label={`打开 ${projectName} 的项目分镜`}>打开项目分镜</a>
      </header>
      {!review && <p className="text-sm text-muted-foreground">尚无正式成片</p>}
      <div className="grid gap-3 lg:grid-cols-2 xl:grid-cols-3">
        {review && (
          <VersionCard title="默认正式成片" work={review} projectName={projectName} href={reviewURL(review)}
            packageSelection={workPackageItem(review)} selected={selectedWorkVersionIds.has(review.workVersionId)}
            onTogglePackage={item => onTogglePackageItem(projectId, item)}>
            {reviewWindow && <a className="text-sm text-primary underline" href={`${reviewURL(review)}#inspection-coverage`}>
              {reviewWindow.full ? "全片检查窗口" : "检查窗口"} {formatInspectionRange(reviewWindow.startMs, reviewWindow.endMs)}
            </a>}
          </VersionCard>
        )}
        {latest && <VersionCard title="最新正式版本" work={latest} projectName={projectName} href={reviewURL(latest)}
          packageSelection={workPackageItem(latest)} selected={selectedWorkVersionIds.has(latest.workVersionId)}
          onTogglePackage={item => onTogglePackageItem(projectId, item)} />}
        {sample && <VersionCard title="真实样片" work={sample} projectName={projectName} href={reviewURL(sample)} />}
      </div>
      <Button variant="ghost" aria-expanded={showHistory} onClick={() => setShowHistory(open => !open)}>
        {showHistory ? "收起正式版本" : "查看全部正式版本"}
      </Button>
      {showHistory && <WorkHistory workspaceId={workspaceId} workId={item.workId} projectName={projectName} initialAfter={historyAfter ?? ""} reviewURL={reviewURL} />}
    </li>
  )
}

function VersionCard({ title, work, projectName, href, packageSelection, selected, onTogglePackage, children }: {
  title: string; work: WorkReviewVersion; projectName: string; href: string
  packageSelection?: WorkPackageInput["items"][number] | null
  selected?: boolean
  onTogglePackage?: (item: WorkPackageInput["items"][number]) => void
  children?: React.ReactNode
}) {
  const sample = work.sampleCoverage
  return (
    <div className="min-w-0 space-y-3 rounded-xl border bg-card p-4">
      <h3 className="font-medium">{title} V{work.ordinal}</h3>
      {sample && <p className="text-sm text-muted-foreground">覆盖 {formatInspectionRange(0, sample.endMs)} · 全片规划 {sample.durationMs / 1000} 秒</p>}
      <WorkReviewAxes work={work} />
      <div className="flex flex-wrap items-center gap-3">
        <a className={buttonVariants({ variant: "outline" })} href={href}
          aria-label={`复核 ${projectName} ${sample ? "样片" : ""}版本 ${work.ordinal}，任务 ${work.taskId.slice(0, 8)}`}
        >查看复核</a>
        {packageSelection && onTogglePackage && <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={selected} aria-label={`将${projectName}版本 ${work.ordinal} 加入批量交付`} onChange={() => onTogglePackage(packageSelection)} />
          加入批量交付
        </label>}
        {children}
      </div>
    </div>
  )
}

function WorkPackageActions({ workspaceId, projectId, selection }: {
  workspaceId: string; projectId: string; selection: WorkPackageInput["items"]
}) {
  const [state, setState] = useState<
    { kind: "idle" } |
    { kind: "loading" } |
    { kind: "success"; restricted: string[] } |
    { kind: "facts"; conflict: WorkPackageFactsConfirmationError["conflict"] } |
    { kind: "error"; accessLost: boolean }
  >({ kind: "idle" })

  if (selection.length === 0) return null

  async function submit(items: WorkPackageInput["items"]) {
    setState({ kind: "loading" })
    try {
      const result = await readWorkPackage(workspaceId, projectId, { items })
      if (result.archive) {
        const binary = atob(result.archive)
        const bytes = Uint8Array.from(binary, character => character.charCodeAt(0))
        const url = URL.createObjectURL(new Blob([bytes], { type: "application/zip" }))
        const link = document.createElement("a")
        link.href = url
        link.download = "works.zip"
        link.click()
        URL.revokeObjectURL(url)
      }
      setState({ kind: "success", restricted: result.restricted })
    } catch (error) {
      if (error instanceof WorkPackageFactsConfirmationError) {
        setState({ kind: "facts", conflict: error.conflict })
        return
      }
      setState({ kind: "error", accessLost: creativeAccessLost(error) })
      notifyCreativeSessionLoss(error)
    }
  }

  function confirmFacts() {
    if (state.kind !== "facts") return
    const confirmed = selection.map(item => {
      const fact = state.conflict.confirmations.find(candidate => candidate.workVersionId === item.workVersionId)
      return fact ? { ...item, confirmation: fact.confirmation } : item
    })
    void submit(confirmed)
  }

  return <section aria-label="批量交付" className="space-y-3 rounded-xl border bg-card p-4">
    <div className="flex flex-wrap items-center gap-3">
      <p className="text-sm">已选择 {selection.length} 个精确版本</p>
      <Button variant="outline" disabled={state.kind === "loading"} onClick={() => void submit(selection)}>
        {state.kind === "loading" ? "正在准备…" : "生成批量交付包"}
      </Button>
    </div>
    {state.kind === "facts" && <div role="alert" className="space-y-2 text-sm">
      <p>商品事实已变化。确认当前事实后，系统会沿原版本清单重新核验。</p>
      <Button size="sm" variant="outline" onClick={confirmFacts}>确认事实并重试</Button>
    </div>}
    {state.kind === "success" && <p role="status" className="text-sm text-muted-foreground">
      {state.restricted.length > 0 ? `已生成可交付项，${state.restricted.length} 项受限并保留原选择。` : "已生成批量交付包。"}
    </p>}
    {state.kind === "error" && <div role="alert" className="text-sm text-destructive">
      {state.accessLost ? "当前会话无法执行批量交付。" : "批量交付暂时失败，请重试。"}
    </div>}
  </section>
}

function WorkHistory({ workspaceId, workId, projectName, initialAfter, reviewURL }: {
  workspaceId: string; workId: string; projectName: string; initialAfter: string
  reviewURL: (work: WorkReviewVersion, after: string) => string
}) {
  const [page, setPage] = useState({ after: initialAfter, attempt: 0 })
  const [result, setResult] = useState<
    { kind: "loading" } | { kind: "loaded"; history: WorkVersionHistory } | { kind: "error"; accessLost: boolean }
  >({ kind: "loading" })

  useEffect(() => {
    const request = new AbortController()
    void listWorkVersionHistory(workspaceId, workId, page.after, request.signal).then(history => {
      if (!request.signal.aborted) setResult({ kind: "loaded", history })
    }).catch(error => {
      if (request.signal.aborted) return
      setResult({ kind: "error", accessLost: creativeAccessLost(error) })
      notifyCreativeSessionLoss(error)
    })
    return () => request.abort()
  }, [workspaceId, workId, page])

  function load(after: string) {
    setResult({ kind: "loading" })
    setPage(current => ({ after, attempt: current.attempt + 1 }))
  }

  return (
    <section aria-label={`${projectName}的正式版本`} className="space-y-3">
      {result.kind === "loading" && <p role="status">正在读取正式版本…</p>}
      {result.kind === "error" && (
        <div role="alert" className="space-y-2 text-sm">
          <p>{result.accessLost ? "当前会话无法查看这些版本。" : "暂时无法读取正式版本。"}</p>
          {!result.accessLost && <Button variant="outline" onClick={() => load(page.after)}>重试</Button>}
        </div>
      )}
      {result.kind === "loaded" && (
        <>
          {result.history.items.length === 0 && <p className="text-sm text-muted-foreground">暂无正式版本。</p>}
          <div className="grid gap-3 lg:grid-cols-2 xl:grid-cols-3">
            {result.history.items.map(work => (
              <VersionCard key={work.workVersionId} title="正式版本" work={work} projectName={projectName} href={reviewURL(work, page.after)} />
            ))}
          </div>
          <div className="flex flex-wrap gap-2">
            {page.after && <Button variant="outline" onClick={() => load("")}>返回最新版本页</Button>}
            {result.history.nextCursor && (
              <Button variant="outline" onClick={() => load(result.history.nextCursor ?? "")}>更早的版本</Button>
            )}
          </div>
        </>
      )}
    </section>
  )
}
