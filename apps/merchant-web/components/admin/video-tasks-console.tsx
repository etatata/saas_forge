"use client"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminVideoTaskTimeline } from "../../../../packages/api-client/src/admin-console"
import { Badge, Detail, Empty, formatTime, LoadState, useConsoleLoad } from "./console-kit"
import { videoTaskFilterQuery, videoTaskTextFilters } from "./video-task-filters"
import { useAdminSession } from "./admin-boundary"
import { VideoTaskCosts } from "./video-task-costs"

const permission = "video_task.read"
const statusLabels: Record<string, string> = {
  awaiting_input: "等待补充", awaiting_confirmation: "等待确认", queued: "已入队",
  running: "执行中", succeeded: "执行成功", failed: "执行失败", canceled: "已取消",
  user_not_continued: "用户未继续",
}
const eventLabels: Record<string, string> = {
  admitted: "受理", stage_queued: "确认入队", confirmation_rejected: "确认被拒",
  local_execution_failed: "本地执行失败", outcome: "任务状态变更",
  script: "发布脚本", keyframe: "发布关键帧", video: "发布镜头视频",
  storyboard_release: "制作发布", provider_attempt: "供应商尝试",
}
const attemptStatusLabels: Record<string, string> = {
  accepted: "供应商已受理", unknown: "结果未知",
  succeeded: "供应商成功", failed: "供应商失败", rejected: "供应商拒绝",
}
const failurePhaseLabels = { preview: "预览", production: "制作", unknown: "未知阶段" }
const waitStageLabels = { input: "等待资料", quote: "等待报价确认", storyboard: "等待分镜确认", sample: "等待样片确认", recovery: "等待恢复", unknown: "未知阶段" }
const failureCauseLabels: Record<string, string> = {
  input_authorization: "输入或授权", balance_budget: "余额或预算", network_timeout: "网络或超时",
  parameter_capability: "参数或能力", rate_limit: "限流", provider_service: "供应商服务",
  content_review: "内容审核", media_processing: "媒体处理或合成", storage_persistence: "存储或落盘",
  user_canceled: "用户取消", internal_execution: "内部执行", unknown: "未知",
}
const percentage = new Intl.NumberFormat("zh-CN", { style: "percent", maximumFractionDigits: 1 })
function formatRate(rate: number | null, numerator: number, denominator: number) {
  const value = rate === null ? "暂无数据" : percentage.format(rate)
  return `${value} (${numerator} / ${denominator})`
}
function formatTaskDuration(ms: number | null | undefined) {
  return ms == null ? "暂无数据" : `${(ms / 1000).toFixed(3)} 秒`
}
const audioRoleLabels: Record<string, string> = { narration: "旁白", background_music: "背景音乐", sound_effect: "音效" }
const settlementLabels = { open: "结算中", settled: "已结算", refunded: "已退回", released: "已释放" }
const selectClass = "h-9 rounded-md border bg-background px-2 text-sm"
const taskListPath = "/admin/video-tasks"

function taskPageHref(path: string, filters: string) {
  return filters ? `${path}?${filters}` : path
}

function useCursorPages() {
  const [history, setHistory] = useState<string[]>([])
  return {
    cursor: history.at(-1) ?? null,
    canGoBack: history.length > 0,
    back: () => setHistory(current => current.slice(0, -1)),
    forward: (cursor: string) => setHistory(current => [...current, cursor]),
    reset: () => setHistory([]),
  }
}

function PageControls({ pages, next }: { pages: ReturnType<typeof useCursorPages>; next: string | null }) {
  if (!pages.canGoBack && !next) return null
  return <div className="flex gap-2">
    <Button variant="outline" size="sm" disabled={!pages.canGoBack} onClick={pages.back}>上一页</Button>
    <Button variant="outline" size="sm" disabled={!next} onClick={() => { if (next) pages.forward(next) }}>下一页</Button>
  </div>
}

export function VideoTasksPage({ filters }: { filters: string }) {
  const router = useRouter()
  const { permissions } = useAdminSession()
  const query = new URLSearchParams(filters)
  const allowedCosts = permissions.includes("cost.read")
  if (!allowedCosts) query.delete("costPurpose")
  const summaryQuery = new URLSearchParams(query)
  summaryQuery.delete("costPurpose")
  const pages = useCursorPages()
  const results = useConsoleLoad(
    signal => adminConsoleAPI.videoTasks(query, pages.cursor, signal),
    JSON.stringify([query.toString(), pages.cursor]),
  )

  const hasDateRange = query.has("fromDate") && query.has("beforeDate")
  const summary = useConsoleLoad(
    hasDateRange ? signal => adminConsoleAPI.videoTaskSummary(summaryQuery, signal) : null,
    summaryQuery.toString(),
  )

  function applyFilters(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const nextFilters = videoTaskFilterQuery(new FormData(event.currentTarget))
    if (nextFilters === filters) {
      pages.reset()
      return
    }
    router.replace(taskPageHref(taskListPath, nextFilters), { scroll: false })
  }

  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold">视频任务</h1>
    <form onSubmit={applyFilters} className="space-y-3 rounded-xl border p-4">
      <div className="grid gap-3 md:grid-cols-3 xl:grid-cols-4">
        <label className="grid gap-1 text-sm">创建开始日<Input type="date" name="fromDate" defaultValue={query.get("fromDate") ?? ""} /></label>
        <label className="grid gap-1 text-sm">创建截止日（不含）<Input type="date" name="beforeDate" defaultValue={query.get("beforeDate") ?? ""} /></label>
        <label className="grid gap-1 text-sm">时区<Input name="timeZone" defaultValue={query.get("timeZone") ?? "Asia/Shanghai"} maxLength={100} /></label>
        <label className="grid gap-1 text-sm">状态
          <select name="status" className={selectClass} defaultValue={query.get("status") ?? ""}>
            <option value="">全部状态</option>
            {Object.entries(statusLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
            <option value="unfinished">未结束</option>
          </select>
        </label>
        {videoTaskTextFilters.map(([name, label]) => <label key={name} className="grid gap-1 text-sm">
          {label}<Input name={name} defaultValue={query.get(name) ?? ""} maxLength={name === "failureReason" ? 64 : 36} />
        </label>)}
        {allowedCosts && <label className="grid gap-1 text-sm">列表费用查看用途
          <select name="costPurpose" className={selectClass} defaultValue={query.get("costPurpose") ?? ""}>
            <option value="">隐藏费用</option>
            <option value="operations_review">运营核查</option>
            <option value="billing_review">账务核查</option>
          </select>
        </label>}
        <label className="grid gap-1 text-sm">失败阶段
          <select name="failurePhase" className={selectClass} defaultValue={query.get("failurePhase") ?? ""}>
            <option value="">全部阶段</option><option value="preview">预览</option><option value="production">制作</option>
          </select>
        </label>
        <label className="grid gap-1 text-sm">失败主因
          <select name="failureCause" className={selectClass} defaultValue={query.get("failureCause") ?? ""}>
            <option value="">全部主因</option>
            {Object.entries(failureCauseLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select>
        </label>
      </div>
      <div className="flex gap-2">
        <Button type="submit">查询</Button>
        <Button type="button" variant="outline" onClick={() => { results.reload(); summary.reload() }}>刷新</Button>
      </div>
    </form>
    {hasDateRange && <section aria-label="任务统计" className="space-y-2 rounded-xl border p-4">
      <h2 className="font-semibold">任务统计</h2>
      <LoadState state={summary.state} permission={permission} onRetry={summary.reload}>{data => <>
        <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Detail label="视频任务">{data.total}</Detail>
          <Detail label="技术成功率">{formatRate(data.technicalSuccessRate, data.succeeded, data.succeeded + data.failed)}</Detail>
          <Detail label="终结覆盖率">{formatRate(data.terminalCoverage, data.total - data.unfinished, data.total)}</Detail>
          {data.firstRound && <Detail label="首轮成功率">
            {formatRate(data.firstRound.successRate, data.firstRound.succeeded, data.firstRound.succeeded + data.firstRound.failed)}
          </Detail>}
          {data.recovery && <Detail label="恢复成功率">
            {formatRate(data.recovery.successRate, data.recovery.succeeded, data.recovery.succeeded + data.recovery.failed)}
          </Detail>}
          {data.providerAttempts && <>
            <Detail label="供应商尝试">{data.providerAttempts.total}</Detail>
            <Detail label="供应商失败率">
              {formatRate(data.providerAttempts.failureRate, data.providerAttempts.failed, data.providerAttempts.succeeded + data.providerAttempts.failed)}
            </Detail>
          </>}
          {data.versionMetrics && <>
            <Detail label="最终作品版本">{data.versionMetrics.total}</Detail>
            <Detail label="机器审核通过率">
              {formatRate(data.versionMetrics.machineReview.passRate, data.versionMetrics.machineReview.passed, data.versionMetrics.machineReview.passed + data.versionMetrics.machineReview.rejected)}
            </Detail>
            <Detail label="人工审核通过率">
              {formatRate(data.versionMetrics.manualReview.passRate, data.versionMetrics.manualReview.passed, data.versionMetrics.manualReview.passed + data.versionMetrics.manualReview.rejected)}
            </Detail>
            <Detail label="用户接受率">
              {formatRate(data.versionMetrics.acceptance.acceptanceRate, data.versionMetrics.acceptance.accepted,
                data.versionMetrics.acceptance.accepted + data.versionMetrics.acceptance.needsRepair + data.versionMetrics.acceptance.declined)}
            </Detail>
          </>}
        </dl>
        {data.userNotContinuedByStage && data.userNotContinuedByStage.length > 0 && <details className="text-sm">
          <summary className="cursor-pointer">用户未继续 · {data.userNotContinued} 项</summary>
          <ul className="mt-2 space-y-1">{data.userNotContinuedByStage.map(wait => <li key={wait.stage}>
            {waitStageLabels[wait.stage]} · {wait.tasks} 项
          </li>)}</ul>
        </details>}
        {data.failureCauses && data.failureCauses.length > 0 && <details className="text-sm">
          <summary className="cursor-pointer">失败主因</summary>
          <ul className="mt-2 space-y-1">{data.failureCauses.map(cause => <li key={`${cause.phase}:${cause.code}`}>
            {failurePhaseLabels[cause.phase]} · {failureCauseLabels[cause.code] ?? cause.code} · {cause.tasks} 项
          </li>)}</ul>
        </details>}
        <p className="text-xs text-muted-foreground">统计读取于 {formatTime(data.readAt)}</p>
      </>}</LoadState>
    </section>}
    {hasDateRange && <VideoTaskCosts filters={filters} allowed={permissions.includes("cost.read")} />}
    <LoadState state={results.state} permission={permission} onRetry={results.reload}>{data => <>
      <p className="text-xs text-muted-foreground">本页读取于 {formatTime(data.readAt)}</p>
      {data.items.length === 0 ? <Empty>没有符合条件的视频任务。</Empty> : <div className="overflow-x-auto rounded-xl border">
        <table className="w-full text-left text-sm">
          <thead className="bg-muted/60 text-muted-foreground">
            <tr>{["任务", "空间与发起人", "项目与请求", "技能与规格", "阶段与状态", "时间", "耗时"].map(label => <th key={label} scope="col" className="p-3 font-medium">{label}</th>)}
              {query.has("costPurpose") && <th scope="col" className="p-3 font-medium">费用与结算</th>}
            </tr>
          </thead>
          <tbody>{data.items.map(task => <tr key={task.id} className="border-t">
            <td className="p-3"><Link className="text-primary underline underline-offset-4" href={taskPageHref(`${taskListPath}/${encodeURIComponent(task.id)}`, filters)}>{task.id}</Link></td>
            <td className="p-3">
              <div>{task.workspaceId}</div>
              <div className="text-muted-foreground">发起人 {task.actorId ?? "无记录"}</div>
            </td>
            <td className="p-3">
              <div>项目 {task.projectId}</div>
              <div>请求 {task.requestId}</div>
              {task.kind === "variant" && <div>变体 {task.variantKey}</div>}
            </td>
            <td className="p-3">
              <div>{task.skillVersionId}</div>
              {task.specification && <>
                <div>分镜版本 {task.specification.storyboardRevision}</div>
                <div className="whitespace-nowrap">{task.specification.aspectRatio} · {task.specification.resolution} · {formatTaskDuration(Number(task.specification.durationMs))}</div>
              </>}
            </td>
            <td className="p-3">
              <Badge tone={task.status === "failed" ? "warning" : "muted"}>{statusLabels[task.status] ?? task.status}</Badge>
              {task.executionPhase && <div>{failurePhaseLabels[task.executionPhase]}</div>}
              {task.failureCause && <div>主因 {failureCauseLabels[task.failureCause] ?? task.failureCause}</div>}
            </td>
            <td className="whitespace-nowrap p-3">
              <div>创建 {formatTime(task.createdAt)}</div>
              {task.confirmedAt && <div>执行放行 {formatTime(task.confirmedAt)}</div>}
              <div>更新 {formatTime(task.updatedAt)}</div>
              {task.endedAt && <div>结束 {formatTime(task.endedAt)}</div>}
            </td>
            <td className="whitespace-nowrap p-3">
              <div>排队 {formatTaskDuration(task.timing?.queueMs)}</div>
              <div>执行 {formatTaskDuration(task.timing?.executionMs)}</div>
              <div>经过 {formatTaskDuration(task.timing?.elapsedMs)}</div>
            </td>
            {query.has("costPurpose") && <td className="whitespace-nowrap p-3">
              {task.finances ? <>
                <div>{task.finances.settlementStates.map(state => settlementLabels[state]).join("、") || "无结算记录"}</div>
                <div>净消耗 {task.finances.linkedCredits?.ledgerCount ? `${task.finances.linkedCredits.net} Credits` : "无关联流水"}</div>
                {task.finances.expenses.length > 0 ? <details>
                  <summary className="cursor-pointer">{task.finances.expenses.length} 条关联费用</summary>
                  <ul>{task.finances.expenses.map(expense => <li key={expense.eventId}>
                    {expense.effectiveShares?.length
                      ? `本任务份额 ${expense.effectiveShares.map(share => `${share.amount} ${expense.currency}`).join("、")}`
                      : expense.actual === null
                        ? expense.estimate ? `实际待确认 · 估算 ${expense.estimate.amount} ${expense.estimate.currency}` : "实际待确认"
                        : `原费用 ${expense.actual} ${expense.currency}`}
                    {expense.actual !== null && !expense.effectiveShares?.length && <div className="text-muted-foreground">
                      {expense.allocationState === "stale" ? "分摊依据已变更" : expense.allocationState === "current" ? "本任务无有效份额" : "份额待分摊"}
                    </div>}
                  </li>)}</ul>
                </details> : <div>无费用记录</div>}
              </> : "暂无数据"}
            </td>}
          </tr>)}</tbody>
        </table>
      </div>}
      <PageControls pages={pages} next={data.pageInfo.nextCursor} />
    </>}</LoadState>
  </div>
}

export function VideoTaskTimelinePage({ id, filters }: { id: string; filters: string }) {
  const { permissions } = useAdminSession()
  const pages = useCursorPages()
  const timeline = useConsoleLoad(
    signal => adminConsoleAPI.videoTaskTimeline(id, pages.cursor, signal),
    JSON.stringify([id, pages.cursor]),
  )
  return <div className="space-y-5">
    <Link href={taskPageHref(taskListPath, filters)} className="text-sm text-primary underline underline-offset-4">返回视频任务</Link>
    <h1 className="text-2xl font-semibold">视频任务详情</h1>
    <LoadState state={timeline.state} permission={permission} onRetry={timeline.reload}>{data => <>
      <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-3">
        <Detail label="任务 ID">{data.task.id}</Detail>
        <Detail label="空间 ID">{data.task.workspaceId}</Detail>
        <Detail label="项目 ID">{data.task.projectId}</Detail>
        <Detail label="请求 ID">{data.task.requestId}</Detail>
        <Detail label="技能版本">{data.task.skillVersionId}</Detail>
        <Detail label="状态">{statusLabels[data.task.status] ?? data.task.status}</Detail>
      </dl>
      <VideoTaskCosts task={data.task} filters={filters} allowed={permissions.includes("cost.read")} />
      <section aria-label="执行时间线" className="space-y-3">
        <div className="flex items-center justify-between gap-3">
          <h2 className="font-semibold">执行时间线</h2>
          <Button variant="outline" size="sm" onClick={timeline.reload}>刷新</Button>
        </div>
        <p className="text-xs text-muted-foreground">本页读取于 {formatTime(data.readAt)}</p>
        {!data.attemptsVisible && <p className="text-sm text-muted-foreground">当前账号无权查看供应商尝试。</p>}
        {data.events.length === 0 ? <Empty>暂无已记录的任务事件。</Empty> : <ol className="space-y-3">
          {data.events.map(event => <li key={`${event.kind}:${event.id}`} className="space-y-2 rounded-xl border p-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <strong>{eventLabels[event.kind] ?? event.kind}</strong>
              {event.status && <Badge tone={event.status === "failed" ? "warning" : "muted"}>{(event.attemptNumber ? attemptStatusLabels : statusLabels)[event.status] ?? event.status}</Badge>}
              <time dateTime={event.occurredAt} className="text-muted-foreground">{formatTime(event.occurredAt)}</time>
            </div>
            <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              <Detail label={event.attemptNumber ? "尝试 ID" : "事件 ID"}>{event.id}</Detail>
              {event.attemptNumber && <Detail label="尝试序号">{event.attemptNumber}</Detail>}
              {event.phase && <Detail label="阶段">{event.phase === "production" ? "制作" : "预览"}</Detail>}
              {event.cycle && <Detail label="代次">{event.cycle}</Detail>}
              {event.revision && <Detail label={event.storyboard ? "分镜修订" : "结果修订"}>{event.revision}</Detail>}
              {event.jobId && <Detail label="作业 ID">{event.jobId}</Detail>}
              {event.confirmationId && <Detail label="确认 ID">{event.confirmationId}</Detail>}
              {event.itemKey && <Detail label="产出项">{event.itemKey}</Detail>}
              {event.reasonCode && <Detail label="原因代码">{event.reasonCode}</Detail>}
              {event.workVersionId && <Detail label="作品版本 ID">{event.workVersionId}</Detail>}
            </dl>
            {event.kind === "provider_attempt" && data.attemptsVisible && permissions.includes("ai_call.read") &&
              <Link className="text-sm text-primary underline" href={`/admin/ai-calls/${encodeURIComponent(event.id)}?${new URLSearchParams({
                ...Object.fromEntries(new URLSearchParams(filters)), callWorkspaceId: data.task.workspaceId,
              })}`}>查看调用详情</Link>}
            {event.kind === "outcome" && event.status === "failed" && event.revision && permissions.includes("ops_ticket.read") &&
              <Link className="text-sm text-primary underline" href={`/admin/tickets?${new URLSearchParams({
                workspaceId: data.task.workspaceId, taskId: id, failureRevision: event.revision,
              })}`}>查看关联工单</Link>}
            {event.storyboard && <ReleasedStoryboard storyboard={event.storyboard} />}
          </li>)}
        </ol>}
        <PageControls pages={pages} next={data.nextCursor} />
      </section>
    </>}</LoadState>
  </div>
}

function ReleasedStoryboard({ storyboard }: { storyboard: NonNullable<AdminVideoTaskTimeline["events"][number]["storyboard"]> }) {
  return <details className="border-t pt-2 text-sm">
    <summary className="cursor-pointer font-medium text-primary">查看镜头和音轨</summary>
    <div className="mt-3 grid gap-4 md:grid-cols-2">
      <div>
        <h3 className="font-medium">镜头</h3>
        {storyboard.shots.length ? <ul className="mt-1 space-y-1">
          {storyboard.shots.map(shot => <li key={shot.id} className="break-all">
            {shot.id} <span className="text-muted-foreground">{shot.startMs}–{shot.endMs} ms</span>
          </li>)}
        </ul> : <Empty>本次发布无镜头记录。</Empty>}
      </div>
      <div>
        <h3 className="font-medium">音轨</h3>
        {storyboard.audioTracks.length ? <ul className="mt-1 space-y-1">
          {storyboard.audioTracks.map(track => <li key={track.id} className="break-all">
            {track.id}{track.role && ` · ${audioRoleLabels[track.role] ?? track.role}`}
            <span className="text-muted-foreground"> {track.startMs}–{track.endMs} ms · 源偏移 {track.offsetMs} ms</span>
          </li>)}
        </ul> : <Empty>本次发布无音轨记录。</Empty>}
      </div>
    </div>
  </details>
}
