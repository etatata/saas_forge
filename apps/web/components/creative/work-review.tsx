"use client"

import { useEffect, useRef, useState } from "react"
import { Clapperboard } from "lucide-react"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button } from "@/components/ui/button"
import { browserActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import {
  readWorkAttachment, readWorkInspections, readWorkReview, saveWorkMaterial, workFileURL, workInspectionPlaybackURL,
  WorkFactsConfirmationError, type WorkFactsConflict, type WorkFilePurpose, type WorkInspectionView, type WorkReviewVersion,
} from "../../../../packages/api-client/src/works"
import { useMerchantSessionScope } from "../auth/merchant-session-context"
import { WorkReviewActions } from "./work-review-actions"
import { WorkInspectionCoverage } from "./work-inspection-coverage"
import { WorkReviewAxes } from "./work-review-axes"

const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/
const revision = /^[1-9][0-9]{0,18}$/

type Props = {
  workspaceId: string
  projectId: string
  versionId: string
  sourceTaskId: string
  sourceRevision: string
  worksReturnPath?: string
}

type ReadState =
  | { kind: "loading" }
  | { kind: "loaded"; work: WorkReviewVersion; inspection: WorkInspectionView | null }
  | { kind: "error"; accessLost: boolean }

type FileIssue = "playback" | "delivery"

export function WorkReview(props: Props) {
  const scope = useMerchantSessionScope()
  const key = JSON.stringify([scope, props.workspaceId, props.projectId, props.versionId, props.sourceTaskId, props.sourceRevision])
  return <Review key={key} scope={scope} {...props} />
}

function Review({ scope, workspaceId, projectId, versionId, sourceTaskId, sourceRevision, worksReturnPath }: Props & { scope: string }) {
  const valid = Boolean(scope && [workspaceId, projectId, versionId].every(id => uuid.test(id)))
  const [read, setRead] = useState<ReadState>({ kind: "loading" })
  const [attempt, setAttempt] = useState(0)
  const [fileIssue, setFileIssue] = useState<FileIssue>()

  useEffect(() => {
    if (!valid) return
    const request = new AbortController()
    void Promise.allSettled([
      readWorkReview(workspaceId, projectId, versionId, request.signal),
      readWorkInspections(workspaceId, projectId, versionId, request.signal),
    ])
      .then(([version, coverage]) => {
        if (request.signal.aborted) return
        if (coverage.status === "rejected" && creativeAccessLost(coverage.reason)) throw coverage.reason
        if (version.status === "rejected") throw version.reason
        const work = version.value
        if (work.projectId !== projectId || work.workVersionId !== versionId || (sourceTaskId && work.taskId !== sourceTaskId)) {
          throw new AuthError("NOT_FOUND")
        }
        const inspection = coverage.status === "fulfilled" ? coverage.value : null
        if (inspection && (inspection.workVersionId !== work.workVersionId || inspection.taskId !== work.taskId ||
          (inspection.file && work.file && (inspection.file.fileId !== work.file.fileId ||
            inspection.file.fileVersionId !== work.file.fileVersionId || inspection.file.sha256 !== work.file.sha256)))) {
          throw new AuthError("NOT_FOUND")
        }
        // The two reads may straddle the first immutable output publication.
        setRead({ kind: "loaded", work, inspection: Boolean(inspection?.file) === Boolean(work.file) ? inspection : null })
      })
      .catch(error => {
        if (request.signal.aborted) return
        const accessLost = creativeAccessLost(error)
        if (accessLost) {
          try {
            browserActionRecovery(scope, ["work-review", projectId, versionId]).clear()
          } catch {
            // A denied view never exposes or retries its stored action.
          }
        }
        setRead({ kind: "error", accessLost })
        notifyCreativeSessionLoss(error)
      })
    return () => request.abort()
  }, [attempt, projectId, scope, sourceTaskId, valid, versionId, workspaceId])

  function refresh(issue?: FileIssue) {
    setFileIssue(issue)
    setRead({ kind: "loading" })
    setAttempt(current => current + 1)
  }

  const projectPath = `/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}`
  const fromShots = uuid.test(sourceTaskId) && revision.test(sourceRevision)
  const back = worksReturnPath || (fromShots
    ? `${projectPath}/shots?${new URLSearchParams({ task: sourceTaskId, revision: sourceRevision })}`
    : `${projectPath}/storyboard`)

  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar workspaceId={workspaceId} section={worksReturnPath ? "works" : "projects"} />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="space-y-3">
            <a href={back} className="text-sm text-primary underline">
              {worksReturnPath ? "返回作品" : fromShots ? "返回镜头制作" : "返回分镜"}
            </a>
            <h1 className="text-3xl font-semibold tracking-tight">成片与复核</h1>
          </div>
          {read.kind === "loaded" && <Button variant="outline" onClick={() => refresh()}>刷新复核状态</Button>}
        </header>
        {!valid ? (
          <p className="text-sm text-muted-foreground">请从镜头制作页打开对应的成片版本。</p>
        ) : read.kind === "loading" ? (
          <p role="status">正在读取作品复核状态…</p>
        ) : read.kind === "error" ? (
          <div role="alert" className="space-y-3 text-sm">
            <p className="text-destructive">{read.accessLost ? "当前会话无法读取此作品版本。" : "暂时无法读取作品复核状态。"}</p>
            {!read.accessLost && <Button variant="outline" onClick={() => refresh(fileIssue)}>重试读取</Button>}
          </div>
        ) : (
          <ReviewDetails scope={scope} workspaceId={workspaceId} work={read.work} inspection={read.inspection} fileIssue={fileIssue} revalidate={refresh} />
        )}
      </main>
    </div>
  )
}

function playbackMessage(work: WorkReviewVersion) {
  if (work.technical === "failed") return "此版本未通过技术核验。请返回镜头制作查看结果。"
  if (!work.file) return "此版本暂无可复核的作品文件。"
  if (work.technical !== "succeeded") return "作品文件仍在等待技术核验。"
  if (work.machineReview === "rejected" || work.manualReview === "rejected") return "此版本内容审核未通过，播放已受限。"
  return "此版本尚无可用于播放授权的机器审核结论。"
}

function ReviewDetails({ scope, workspaceId, work, inspection, fileIssue, revalidate }: {
  scope: string
  workspaceId: string
  work: WorkReviewVersion
  inspection: WorkInspectionView | null
  fileIssue?: FileIssue
  revalidate: (issue?: FileIssue) => void
}) {
  const [player, setPlayer] = useState<{ url: string; count: number }>()
  const video = useRef<HTMLVideoElement>(null)
  const [delivery, setDelivery] = useState<"idle" | "pending" | "failed">("idle")
  const [workFacts, setWorkFacts] = useState<{ conflict: WorkFactsConflict; action: "export" | "material_reuse" }>()
  const [materialSaved, setMaterialSaved] = useState(false)
  const active = useRef<AbortController | null>(null)
  useEffect(() => () => active.current?.abort(), [])
  useEffect(() => {
    if (player) video.current?.focus()
  }, [player])

  const canPlay = Boolean(work.file && work.playbackRequestable && (inspection?.status !== "ready" || (inspection.file && inspection.playbackRequestable)))
  const inspectionCanPlay = Boolean(canPlay && inspection?.playbackRequestable && inspection.file && inspection.window)
  const inspectionWindow = inspection?.window
  const sample = work.sampleCoverage

  function openPlayer(range?: NonNullable<WorkInspectionView["window"]>) {
    if (!canPlay) return
    try {
      const url = range && inspection
        ? workInspectionPlaybackURL(workspaceId, work.projectId, { ...inspection, window: range })
        : workFileURL(workspaceId, work, "review_playback")
      setPlayer(previous => ({ url, count: (previous?.count ?? 0) + 1 }))
    } catch {
      revalidate("playback")
    }
  }

  async function save(purpose: Exclude<WorkFilePurpose, "review_playback"> | "material_reuse", confirmation?: string) {
    if (active.current || !work.file || !work.deliveryRequestable) return
    const request = new AbortController()
    active.current = request
    setDelivery("pending")
    setWorkFacts(undefined)
    try {
      if (purpose === "material_reuse") {
        await saveWorkMaterial(workspaceId, work, request.signal, confirmation)
        if (!request.signal.aborted) {
          setMaterialSaved(true)
          setDelivery("idle")
        }
        return
      }
      const blob = await readWorkAttachment(workspaceId, work, purpose, request.signal, confirmation)
      if (request.signal.aborted) return
      const url = URL.createObjectURL(blob)
      const link = document.createElement("a")
      link.href = url
      link.download = `work-v${work.ordinal}.mp4`
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      setDelivery("idle")
    } catch (error) {
      if (request.signal.aborted) return
      if (error instanceof WorkFactsConfirmationError && purpose !== "original_download") {
        setWorkFacts({ conflict: error.conflict, action: purpose })
        setDelivery("idle")
      } else if (creativeAccessLost(error)) {
        revalidate("delivery")
      } else {
        setDelivery("failed")
      }
      notifyCreativeSessionLoss(error)
    } finally {
      if (active.current === request) active.current = null
    }
  }

  const downloadable = Boolean(!sample && work.file && work.deliveryRequestable)
  return (
    <div className="grid items-start gap-5 xl:grid-cols-[minmax(0,3fr)_minmax(18rem,2fr)]">
      <div className="min-w-0 space-y-5">
        <section aria-label="作品播放" className="space-y-3 rounded-2xl border bg-card p-3">
          {player ? (
            <video
              key={player.count}
              ref={video}
              className="max-h-[70vh] w-full rounded-xl bg-black"
              src={player.url}
              controls
              controlsList="nodownload"
              playsInline
              tabIndex={0}
              aria-label={`${sample ? "样片" : "作品"} V${work.ordinal} 复核播放`}
              onError={() => revalidate("playback")}
            />
          ) : (
            <div className="grid aspect-video min-h-48 place-items-center rounded-xl bg-muted p-6 text-center">
              <div className="grid max-w-sm justify-items-center gap-3">
                <Clapperboard className="size-7 text-muted-foreground" aria-hidden />
                {canPlay ? (
                  <p className="text-sm text-muted-foreground">选择范围后打开此版本的复核播放器。</p>
                ) : (
                  <p className="text-sm text-muted-foreground">{playbackMessage(work)}</p>
                )}
              </div>
            </div>
          )}
          {canPlay && <div className="flex flex-wrap items-center gap-2">
            {inspectionCanPlay && inspectionWindow && <Button onClick={() => openPlayer(inspectionWindow)}>{sample ? "复核样片" : inspectionWindow.full ? "复核全片" : "复核检查窗口"}</Button>}
            {(!inspectionWindow?.full || !inspectionCanPlay) && <Button variant="outline" onClick={() => openPlayer()}>{sample ? "打开样片播放器" : inspectionWindow ? "复核完整成片" : "打开复核播放器"}</Button>}
            {fileIssue === "playback" && <p role="alert" className="text-sm">暂时无法播放，请重试读取此版本。</p>}
          </div>}
        </section>
        <WorkInspectionCoverage inspection={inspection} sample={Boolean(sample)} canPlay={inspectionCanPlay} onLocate={openPlayer} />
      </div>
      <section aria-labelledby="work-review-status" className="space-y-5 rounded-2xl border bg-card p-5">
        <h2 id="work-review-status" className="text-xl font-semibold">{sample ? "真实样片" : "成片"} V{work.ordinal}</h2>
        {sample && <p className="text-sm text-muted-foreground">样片覆盖 0–{sample.endMs / 1000} 秒 · 全片规划 {sample.durationMs / 1000} 秒</p>}
        <WorkReviewAxes work={work} />
        {work.file && <WorkReviewActions scope={scope} workspaceId={workspaceId} work={{ ...work, file: work.file }} refresh={revalidate} />}
        {downloadable ? (
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" disabled={delivery === "pending"} onClick={() => void save("original_download")}>下载原件</Button>
            <Button disabled={delivery === "pending"} onClick={() => void save("export")}>导出 MP4</Button>
            <Button variant="outline" disabled={delivery === "pending" || materialSaved} onClick={() => void save("material_reuse")}>转为素材</Button>
            {materialSaved && <div role="status" className="basis-full text-sm">已保存。 <a className="underline" href={`/w/${encodeURIComponent(workspaceId)}/assets/materials#work-materials`}>查看素材库</a></div>}
            {workFacts && <section aria-label="核对商品差异" className="basis-full space-y-3 rounded-lg border p-3 text-sm">
              <h3 className="font-medium">{workFacts.action === "export" ? "导出前" : "转为素材前"}核对商品差异</h3>
              <ul className="space-y-2">
                {workFacts.conflict.changes.map(change => <li key={change.profileId}>
                  <p className="font-medium">{change.name || "商品"}</p>
                  {change.promotionExpired && <p>活动已截止</p>}
                  {(change.before.price !== change.current.price || change.before.currency !== change.current.currency) &&
                    <p>售价由 {formatWorkPrice(change.before)} 变为 {formatWorkPrice(change.current)}</p>}
                  {change.before.salesStatus !== change.current.salesStatus &&
                    <p>销售状态由 {change.before.salesStatus || "未填写"} 变为 {change.current.salesStatus || "未填写"}</p>}
                  {change.before.promotionEndsAt !== change.current.promotionEndsAt &&
                    <p>活动截止时间由 {formatWorkDeadline(change.before.promotionEndsAt)} 变为 {formatWorkDeadline(change.current.promotionEndsAt)}</p>}
                </li>)}
              </ul>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" onClick={() => void save(workFacts.action, workFacts.conflict.confirmation)}>{workFacts.action === "export" ? "确认差异并导出" : "确认差异并转为素材"}</Button>
                <Button size="sm" variant="outline" onClick={() => setWorkFacts(undefined)}>取消</Button>
              </div>
            </section>}
            {(delivery === "failed" || fileIssue === "delivery") && <p role="alert" className="basis-full text-sm text-destructive">无法交付此版本，请刷新复核状态后重试。</p>}
          </div>
        ) : !sample && (
          <p className="text-sm text-muted-foreground">技术、审核、质量和接受均符合条件后，才可下载或导出此版本。</p>
        )}
      </section>
    </div>
  )
}

function formatWorkPrice(facts: { price?: string; currency?: string }) {
  return facts.price ? [facts.price, facts.currency].filter(Boolean).join(" ") : "未填写"
}

function formatWorkDeadline(value?: string) {
  return value ? new Date(value).toLocaleString() : "未填写"
}
