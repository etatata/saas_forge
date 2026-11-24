"use client"

import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { useMerchantSessionScope } from "../auth/merchant-session-context"
import {
  browserActionRecovery,
  recoveryError,
  recoveryToken,
  type ActionRecovery,
} from "../../../../packages/api-client/src/action-recovery"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeError } from "../../../../packages/api-client/src/creative-errors"
import {
  storyboardProduction,
  type MarketingBudget,
  type NativeVideoPlanCandidate,
  type StoryboardBudgetQuote,
  type StoryboardDocument,
  type StoryboardProductionInput,
} from "../../../../packages/api-client/src/storyboard-documents"
import { frozenTimelineProfile, hasPublishedMarketingPreview } from "../../../../packages/api-client/src/storyboard-timeline"

type ProductionLocator = {
  key: string
  input: StoryboardProductionInput
  releaseId?: string
}
type Props = {
  workspaceId: string
  projectId: string
  board: StoryboardDocument
  selectedTaskId?: string
  readyPreviewTask: string
  onPreviewTaskChange: (taskId: string, showPreview: boolean) => void
  onPreviewStale: (taskId: string) => void
  dirty: boolean
  disabled?: boolean
  onEnableTimeline: (
    profile: NonNullable<ReturnType<typeof frozenTimelineProfile>>
  ) => void
  onAdoptPlan: (candidate: NativeVideoPlanCandidate) => boolean
  onAccessLost?: (error: unknown) => boolean
  onQuoteChanged?: () => void
}

function readLocator(raw: unknown): ProductionLocator | null {
  if (raw === null) return null
  if (!raw || typeof raw !== "object") throw new Error(recoveryError)
  const { key, input, releaseId } = raw as Partial<ProductionLocator>
  if (
    !recoveryToken(key) ||
    !input ||
    !recoveryToken(input.videoTaskId) ||
    !/^\d+$/.test(input.expectedRevision) ||
    !/^\d+$/.test(input.expectedProjectRevision) ||
    (input.quoteId !== undefined && !recoveryToken(input.quoteId)) ||
    (releaseId !== undefined && !recoveryToken(releaseId))
  )
    throw new Error(recoveryError)
  const { videoTaskId, expectedRevision, expectedProjectRevision, quoteId } =
    input
  return {
    key,
    input: {
      videoTaskId,
      expectedRevision,
      expectedProjectRevision,
      ...(quoteId ? { quoteId } : {}),
    },
    ...(releaseId ? { releaseId } : {}),
  }
}

export function StoryboardBudget({
  workspaceId,
  projectId,
  board,
  selectedTaskId,
  readyPreviewTask,
  onPreviewTaskChange,
  onPreviewStale,
  dirty,
  disabled,
  onEnableTimeline,
  onAdoptPlan,
  onAccessLost,
  onQuoteChanged,
}: Props) {
  const scope = useMerchantSessionScope()
  const [budgets, setBudgets] = useState<MarketingBudget[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [quote, setQuote] = useState<StoryboardBudgetQuote | null>(null)
  const [plan, setPlan] = useState<NativeVideoPlanCandidate | null>(null)
  const [locator, setLocator] = useState<ProductionLocator | null>(null)
  const [recoveryFailed, setRecoveryFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const controller = useRef<AbortController | null>(null)
  const recovery = useRef<ActionRecovery | null>(null)
  const quoteIntent = useRef("")
  useEffect(() => {
    const request = new AbortController()
    controller.current = request
    void Promise.resolve().then(async () => {
      let saved: ProductionLocator | null = null
      try {
        recovery.current = browserActionRecovery(scope, [
          "storyboard-production",
          projectId,
        ])
        if (recovery.current.workspaceId !== workspaceId)
          throw new Error(recoveryError)
        saved = readLocator(recovery.current.read())
        if (!request.signal.aborted) setLocator(saved)
      } catch {
        if (!request.signal.aborted) setRecoveryFailed(true)
      }
      try {
        const page = await storyboardProduction.budgets(
          workspaceId,
          projectId,
          request.signal
        )
        if (request.signal.aborted) return
        setBudgets(page.items)
      } catch (e) {
        if (!request.signal.aborted && !onAccessLost?.(e))
          setError(creativeError(e, "项目总预算", "读取"))
      } finally {
        if (!request.signal.aborted) setLoading(false)
      }
    })
    return () => request.abort()
  }, [scope, workspaceId, projectId, onAccessLost, attempt])
  const unsettled = !!locator && !locator.releaseId
  const task = selectedTaskId || locator?.input.videoTaskId || budgets[0]?.videoTaskId || ""
  const budget = budgets.find((item) => item.videoTaskId === task)
  const showPreview = !!task && (!budget || hasPublishedMarketingPreview(budget))
  const awaitingPreview = showPreview && readyPreviewTask !== task
  useEffect(() => {
    if (!loading) onPreviewTaskChange(task, showPreview)
  }, [loading, onPreviewTaskChange, showPreview, task])
  const profile = budget && frozenTimelineProfile(budget)
  const isTimeline = board.content.schemaVersion === 2
  const alreadyReleased =
    !!locator?.releaseId &&
    locator.input.videoTaskId === task &&
    locator.input.expectedRevision === board.revision
  const canReview =
    !!budget && !dirty && !disabled && !busy && !loading && !unsettled
  const canSubmit =
    canReview &&
    !awaitingPreview &&
    board.confirmed &&
    (!isTimeline || !!board.content.nativeVideoPlan) &&
    !alreadyReleased &&
    !recoveryFailed
  const input = () => ({
    videoTaskId: task,
    expectedRevision: board.revision,
    expectedProjectRevision: board.projectRevision,
  })
  const statusLink = (selection: StoryboardProductionInput) =>
    `/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}/shots?task=${encodeURIComponent(selection.videoTaskId)}&revision=${encodeURIComponent(selection.expectedRevision)}`

  async function previewPlan() {
    const request = controller.current
    if (!canReview || !request) return
    setBusy(true)
    setError("")
    setPlan(null)
    try {
      const candidate = await storyboardProduction.previewNativePlan(
        workspaceId,
        projectId,
        input(),
        request.signal
      )
      if (!request.signal.aborted) {
        if (
          candidate.videoTaskId !== task ||
          candidate.documentDigest !== board.digest ||
          candidate.documentRevision !== board.revision ||
          candidate.projectRevision !== board.projectRevision
        )
          throw new AuthError("CONFLICT")
        setPlan(candidate)
      }
    } catch (e) {
      if (!request.signal.aborted && !onAccessLost?.(e))
        setError(
          e instanceof AuthError && e.code === "MARKETING_PLAN_LIMIT"
            ? "编辑总时长或制作规格超出原确认范围。请核对已确认范围，必要时新建请求。"
            : creativeError(e, "原生镜头范围", "核对")
        )
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }
  async function prepare() {
    const request = controller.current
    if (!canSubmit || !request) return
    setBusy(true)
    setError("")
    quoteIntent.current ||= crypto.randomUUID()
    try {
      const next = await storyboardProduction.quote(
        workspaceId,
        projectId,
        input(),
        quoteIntent.current,
        request.signal
      )
      if (!request.signal.aborted) {
        setQuote(next)
        onQuoteChanged?.()
      }
    } catch (e) {
      if (!request.signal.aborted && e instanceof AuthError && ["MARKETING_PREVIEW_NOT_READY", "LICENSE_BLOCKED"].includes(e.code))
        onPreviewStale(task)
      if (!request.signal.aborted && !onAccessLost?.(e))
        setError(creativeError(e, "分镜预算", "核对"))
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }
  async function release(original?: ProductionLocator) {
    const request = controller.current
    if (
      !request ||
      disabled ||
      busy ||
      recoveryFailed ||
      (!original && (!canSubmit || !quote))
    )
      return
    if (
      !original &&
      quote?.additionalCredits !== "0" &&
      !window.confirm(
        `确认新增预占 ${quote?.additionalCredits} Credits，并在总预算内制作当前分镜？`
      )
    )
      return
    const action = original ?? {
      key: crypto.randomUUID(),
      input: {
        ...input(),
        ...(quote?.quoteId ? { quoteId: quote.quoteId } : {}),
      },
    }
    setError("")
    try {
      if (!recovery.current) throw new Error(recoveryError)
      recovery.current.write(action)
      setLocator(action)
    } catch {
      setRecoveryFailed(true)
      return
    }
    setBusy(true)
    try {
      const result = await storyboardProduction.release(
        workspaceId,
        projectId,
        action.input,
        action.key,
        request.signal
      )
      if (request.signal.aborted) return
      if (
        result.projectId !== projectId ||
        result.workspaceId !== workspaceId ||
        result.videoTaskId !== action.input.videoTaskId ||
        result.revision !== action.input.expectedRevision ||
        !recoveryToken(result.id)
      )
        throw new Error("unexpected production result")
      const done = { ...action, releaseId: result.id }
      try {
        recovery.current.write(done)
      } catch {
        setRecoveryFailed(true)
      }
      setLocator(done)
      onQuoteChanged?.()
    } catch (e) {
      if (request.signal.aborted || onAccessLost?.(e)) return
      if (e instanceof AuthError && ["MARKETING_PREVIEW_NOT_READY", "LICENSE_BLOCKED"].includes(e.code))
        onPreviewStale(action.input.videoTaskId)
      if (
        e instanceof AuthError &&
        [
          "CONFLICT",
          "INVALID_INPUT",
          "QUOTE_EXPIRED",
          "MARKETING_PLAN_LIMIT",
          "MARKETING_PREVIEW_NOT_READY",
          "ADDITIONAL_QUOTE_REQUIRED",
          "INSUFFICIENT_CREDITS",
          "MEMBER_FEE_LIMIT",
          "LICENSE_BLOCKED",
        ].includes(e.code)
      ) {
        try {
          recovery.current.clear()
          setLocator(null)
          setQuote(null)
          quoteIntent.current = ""
          setError(creativeError(e, "制作范围", "提交"))
        } catch {
          setRecoveryFailed(true)
        }
      } else setError("制作提交结果待核对。请恢复原动作。")
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }
  const allowances = budget?.parameterSnapshot.marketing_regeneration?.value
  const displayed = plan?.plan ?? board.content.nativeVideoPlan
  return (
    <section
      className="space-y-4 rounded-2xl border p-5"
      aria-labelledby="storyboard-budget"
    >
      <h2 id="storyboard-budget" className="font-semibold">
        总报价与制作
      </h2>
      {recoveryFailed && (
        <p role="alert" className="text-sm text-destructive">
          {recoveryError}
        </p>
      )}
      {unsettled && locator && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border p-3 text-sm">
          <span>
            原制作结果待核对 · 分镜修订 {locator.input.expectedRevision}
            {locator.input.videoTaskId !== task && ` · 任务 ${locator.input.videoTaskId.slice(0, 8)}`}
          </span>
          <Button
            variant="outline"
            disabled={disabled || busy || recoveryFailed}
            onClick={() => void release(locator)}
          >
            恢复原制作动作
          </Button>
        </div>
      )}
      {locator?.releaseId && (
        <p role="status" className="rounded-lg bg-muted p-3 text-sm">
          分镜修订 {locator.input.expectedRevision} 已提交制作。{" "}
          <a
            className="font-medium text-primary underline"
            href={statusLink(locator.input)}
          >
            查看镜头制作
          </a>
        </p>
      )}
      {loading ? (
        <p role="status" className="text-sm text-muted-foreground">
          正在读取已确认总预算…
        </p>
      ) : budgets.length === 0 && !error ? (
        <p className="text-sm text-muted-foreground">
          该项目暂无已确认的营销总报价。请先完成总报价确认，再在此确认并制作。
        </p>
      ) : null}
      {budgets.length > 0 && (
          <div className="flex flex-wrap items-end gap-4">
            <label className="grid gap-2 text-sm">
              营销请求
              <select
                className="h-9 rounded-lg border bg-background px-3"
                value={task}
                disabled={busy || unsettled}
                onChange={(event) => {
                  const chosen = budgets.find(item => item.videoTaskId === event.target.value)
                  if (!chosen) return
                  onPreviewTaskChange(chosen.videoTaskId, hasPublishedMarketingPreview(chosen))
                  setQuote(null)
                  setPlan(null)
                  setError("")
                  quoteIntent.current = ""
                }}
              >
                {!budget && task && <option value={task}>当前请求暂无已确认预算</option>}
                {budgets.map((item, i) => (
                  <option key={item.id} value={item.videoTaskId}>
                    营销请求 {i + 1} ·{" "}
                    {new Date(item.createdAt).toLocaleString("zh-CN")}
                  </option>
                ))}
              </select>
            </label>
            {budget && <p className="text-sm">
              已确认上限 <strong>{budget.maxCredits} Credits</strong>
            </p>}
          </div>
      )}
      {budget && (
        <>
          {profile && <p className="text-sm">原制作规范：{profile.name}</p>}
          {!isTimeline && profile && (
            <Button
              variant="outline"
              disabled={!canReview}
              onClick={() => onEnableTimeline(profile)}
            >
              在新修订启用字幕与音轨
            </Button>
          )}
          {isTimeline && (
            <div className="space-y-3 rounded-lg border p-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h3 className="text-sm font-medium">原生镜头时间与剪辑</h3>
                <Button
                  variant="outline"
                  disabled={!canReview}
                  onClick={() => void previewPlan()}
                >
                  核对原生镜头范围
                </Button>
              </div>
              {displayed ? (
                <>
                  <p className="text-sm">
                    编辑总时长 {board.content.durationMs} 毫秒 · 实际原生请求{" "}
                    {displayed.totalNativeSeconds} 秒
                  </p>
                  <ul className="space-y-1 text-sm text-muted-foreground">
                    {displayed.shots.map((shot, index) => (
                      <li key={shot.shotId}>
                        镜头 {index + 1} · 成片 {shot.editStartMs}–
                        {shot.editEndMs} 毫秒 · 请求 {shot.nativeSeconds} 秒 ·
                        源裁剪 {shot.sourceStartMs}–{shot.sourceEndMs} 毫秒
                      </li>
                    ))}
                  </ul>
                </>
              ) : (
                <p className="text-sm text-muted-foreground">
                  保存已核对字幕的分镜，再核对并保存原生规划。
                </p>
              )}
              {plan && (
                <>
                  <p className="text-sm">
                    候选预计增量 {plan.additionalCredits}{" "}
                    Credits，核对预算后显示有效报价。
                  </p>
                  <div className="flex flex-wrap gap-3">
                    <Button variant="outline" onClick={() => setPlan(null)}>
                      取消原生候选
                    </Button>
                    <Button
                      disabled={!canReview}
                      onClick={() => {
                        if (onAdoptPlan(plan)) setPlan(null)
                        else setError("分镜来源已变化，请重新核对原生范围。")
                      }}
                    >
                      采用原生候选
                    </Button>
                  </div>
                </>
              )}
            </div>
          )}
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b">
                  <th className="py-2">计费范围</th>
                  <th>数量上限</th>
                  <th>额度上限</th>
                </tr>
              </thead>
              <tbody>
                {budget.lines.map((line) => (
                  <tr key={line.key} className="border-b">
                    <td className="py-2">
                      {typeof line.capabilitySpec.name === "string"
                        ? line.capabilitySpec.name
                        : line.key}
                    </td>
                    <td>
                      {line.maxQuantity} {line.unit}
                    </td>
                    <td>{line.maxCredits} Credits</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {allowances && typeof allowances === "object" && (
            <p className="text-xs text-muted-foreground">
              本次总报价包含的重新生成次数：
              {Object.entries(allowances)
                .map(
                  ([key, value]) =>
                    `${({ script: "脚本", storyboard: "分镜", storyboardImage: "每张关键帧", voicePreview: "每段配音预览", shotVideo: "镜头视频" } as Record<string, string>)[key] ?? key} ${String(value)} 次`
                )
                .join("；")}
              。
            </p>
          )}
          {awaitingPreview && <p role="status" className="text-sm text-muted-foreground">请在阶段产出中核对原任务状态，再确认制作。</p>}
          <div className="flex flex-wrap gap-3">
            <Button
              variant="outline"
              disabled={!canSubmit}
              onClick={() => void prepare()}
            >
              核对预算
            </Button>
            {quote && (
              <Button disabled={!canSubmit} onClick={() => void release()}>
                {quote.additionalCredits === "0"
                  ? "确认并制作（不新增预占）"
                  : `确认增量 ${quote.additionalCredits} Credits 并制作`}
              </Button>
            )}
          </div>
          {board.confirmed && !alreadyReleased && !unsettled && (
            <a
              className="text-sm font-medium text-primary underline"
              href={statusLink(input())}
            >
              查询此修订的制作状态
            </a>
          )}
          {quote && (
            <p role="status" className="text-sm">
              {quote.additionalCredits === "0"
                ? "当前范围已在总报价上限内，无需再次报价。"
                : `仅新增 ${quote.additionalCredits} Credits；报价有效至 ${new Date(quote.expiresAt).toLocaleString("zh-CN")}。`}
            </p>
          )}
        </>
      )}
      {error && (
        <div role="alert" className="space-y-2 text-sm text-destructive">
          <p>{error}</p>
          {!budget && (
            <Button
              variant="outline"
              disabled={loading}
              onClick={() => {
                setError("")
                setLoading(true)
                setAttempt((value) => value + 1)
              }}
            >
              重试读取预算
            </Button>
          )}
        </div>
      )}
    </section>
  )
}
