"use client"

import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { browserActionRecovery, recoveryError, recoveryToken } from "../../../../packages/api-client/src/action-recovery"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeError } from "../../../../packages/api-client/src/creative-errors"
import {
  confirmMarketingPreviewRegeneration, marketingPreviewKeyframeUrl, quoteMarketingPreviewRegeneration,
  readMarketingStagePreview, regenerateMarketingPreview, type MarketingRegenerationInput,
  type MarketingRegenerationQuote, type MarketingStagePreview,
} from "../../../../packages/api-client/src/marketing-quotes"
import { StoryboardMediaPreview } from "./storyboard-media-preview"

const messages: Record<MarketingStagePreview["status"], string> = {
  pending: "等待确认总报价。",
  awaiting_input: "任务正在补资料，报价待运营确认补件后恢复。",
  queued: "预览已排队，等待发布产出。",
  running: "正在准备预览，以下是已发布的产出。",
  ready: "脚本和关键帧已发布，可核对分镜。",
  failed: "部分预览未完成，请核对原任务的状态。",
  canceled: "此预览已停止。",
}

type ReadState =
  | { kind: "loading" }
  | { kind: "ready"; preview: MarketingStagePreview }
  | { kind: "error"; message: string }

type RegenerationLocator = { input: MarketingRegenerationInput; key: string } & (
  | { mode: "included" | "quote" }
  | { mode: "confirm"; quoteId: string; confirmKey: string }
)

function readRegenerationLocator(raw: unknown): RegenerationLocator | null {
  if (raw === null) return null
  const record = raw as Partial<RegenerationLocator>
  if (!record?.input || !recoveryToken(record.key) || !recoveryToken(record.input.outputId) ||
      !["script_and_storyboard", "keyframe"].includes(record.input.kind)) throw new Error(recoveryError)
  const common = { input: record.input, key: record.key }
  if (record.mode === "confirm" && recoveryToken(record.quoteId) && recoveryToken(record.confirmKey)) {
    return { ...common, mode: "confirm", quoteId: record.quoteId, confirmKey: record.confirmKey }
  }
  if (record.mode === "quote") return { ...common, mode: "quote" }
  if (record.mode === "included" || record.mode === undefined) return { ...common, mode: "included" }
  throw new Error(recoveryError)
}

const rejectedActions = ["INVALID_INPUT", "NOT_FOUND", "FORBIDDEN", "CONFLICT", "LICENSE_BLOCKED", "MARKETING_PREVIEW_NOT_READY", "QUOTE_EXPIRED", "ADDITIONAL_QUOTE_REQUIRED", "MEMBER_FEE_LIMIT"]

export function MarketingStagePreviewPanel({ workspaceId, projectId, taskId, sessionScope, onReadiness, onAdopt }: {
  workspaceId: string
  projectId: string
  taskId: string
  sessionScope: string
  onReadiness: (taskId: string, ready: boolean) => void
  onAdopt?: (candidate: NonNullable<MarketingStagePreview["regenerated"]>) => void
}) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<ReadState>({ kind: "loading" })
  const [locator, setLocator] = useState<RegenerationLocator | null>(null)
  const [quote, setQuote] = useState<MarketingRegenerationQuote | null>(null)
  const [sending, setSending] = useState(false)
  const [actionMessage, setActionMessage] = useState("")
  const [actionBlocked, setActionBlocked] = useState(false)
  function recovery() {
    return browserActionRecovery(sessionScope, ["marketing-regeneration", projectId, taskId])
  }
  async function regenerate(input?: MarketingRegenerationInput, quoteRequired = false, confirm = false) {
    if (sending || actionBlocked) return
    setSending(true)
    setActionMessage("")
    try {
      const storage = recovery()
      const existing = readRegenerationLocator(storage.read())
      let pending: RegenerationLocator | undefined = existing ?? (input && { input, key: crypto.randomUUID(), mode: quoteRequired ? "quote" : "included" })
      if (!pending) return
      if (confirm) {
        if (!quote || pending.mode !== "quote") return
        pending = { ...pending, mode: "confirm", quoteId: quote.quoteId, confirmKey: crypto.randomUUID() }
      }
      if (!existing || confirm) storage.write(pending)
      setLocator(pending)
      try {
        let receipt
        if (pending.mode === "included") {
          try {
            receipt = await regenerateMarketingPreview(workspaceId, projectId, taskId, pending.input, pending.key)
          } catch (error) {
            if (!(error instanceof AuthError) || error.code !== "ADDITIONAL_QUOTE_REQUIRED") throw error
            pending = { ...pending, mode: "quote", key: crypto.randomUUID() }
            storage.write(pending)
            setLocator(pending)
          }
        }
        if (pending.mode === "quote") {
          const priced = await quoteMarketingPreviewRegeneration(workspaceId, projectId, taskId, pending.input, pending.key)
          if (!recoveryToken(priced.quoteId) || !/^[0-9]+$/.test(priced.maxCredits) || !Number.isFinite(Date.parse(priced.expiresAt))) throw new Error("invalid regeneration quote")
          if (priced.status === "open") {
            setQuote(priced)
            return
          }
          setActionMessage("原重生成报价已结束，请刷新阶段产出。")
        } else if (pending.mode === "confirm") {
          receipt = await confirmMarketingPreviewRegeneration(workspaceId, projectId, taskId, pending.quoteId, pending.confirmKey)
        }
        if (receipt && (receipt.videoTaskId !== taskId || !recoveryToken(receipt.scopeId))) throw new Error("invalid regeneration receipt")
        storage.clear()
        setLocator(null)
        setQuote(null)
        refresh()
      } catch (error) {
        if (pending.mode === "confirm" && error instanceof AuthError && error.code === "INSUFFICIENT_CREDITS") {
          const unconfirmed: RegenerationLocator = { input: pending.input, key: pending.key, mode: "quote" }
          storage.write(unconfirmed)
          setLocator(unconfirmed)
          setActionMessage("可用积分不足。补充积分后可重新确认这份报价。")
        } else if (error instanceof AuthError && rejectedActions.includes(error.code)) {
          storage.clear()
          setLocator(null)
          setQuote(null)
          setActionMessage(error.code === "QUOTE_EXPIRED"
            ? "重生成报价已过期，请重新获取报价。"
            : creativeError(error, "阶段产出", "重新生成"))
        } else {
          setActionMessage(pending.mode === "quote" ? "报价结果待核对。请恢复原报价。" : "提交结果待核对。请恢复原重生成动作。")
        }
      }
    } catch {
      setActionBlocked(true)
      setActionMessage(recoveryError)
    } finally {
      setSending(false)
    }
  }
  function cancelQuote() {
    try {
      const storage = recovery()
      if (readRegenerationLocator(storage.read())?.mode !== "quote") return
      storage.clear()
      setLocator(null)
      setQuote(null)
      setActionMessage("")
    } catch {
      setActionBlocked(true)
      setActionMessage(recoveryError)
    }
  }
  function refresh() {
    setState({ kind: "loading" })
    onReadiness(taskId, false)
    setAttempt(value => value + 1)
  }

  useEffect(() => {
    const request = new AbortController()
    void readMarketingStagePreview(workspaceId, projectId, taskId, request.signal).then(preview => {
      if (request.signal.aborted) return
      if (preview.videoTaskId !== taskId) throw new AuthError("NOT_FOUND")
      try {
        const storage = browserActionRecovery(sessionScope, ["marketing-regeneration", projectId, taskId])
        setLocator(readRegenerationLocator(storage.read()))
      } catch {
        setActionBlocked(true)
        setActionMessage(recoveryError)
      }
      setState({ kind: "ready", preview })
      onReadiness(taskId, preview.productionConfirmable)
    }).catch(error => {
      if (!request.signal.aborted) {
        onReadiness(taskId, false)
        setState({ kind: "error", message: creativeError(error, "此任务的阶段产出", "读取") })
      }
    })
    return () => request.abort()
  }, [attempt, onReadiness, projectId, sessionScope, taskId, workspaceId])

  const available = !locator && !sending && !actionBlocked
  const canRegenerate = state.kind === "ready" && state.preview.productionConfirmable && available
  const canRequoteKeyframe = state.kind === "ready" && state.preview.keyframeRequoteAvailable && available

  return (
    <section aria-labelledby="marketing-stage-preview" className="space-y-4 rounded-2xl border bg-card p-5">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="marketing-stage-preview" className="font-semibold">营销阶段产出</h2>
        <Button variant="outline" size="sm" disabled={state.kind === "loading"} onClick={refresh}>刷新阶段产出</Button>
      </header>
      {state.kind === "loading" && <p role="status" className="text-sm">正在读取原任务的阶段产出…</p>}
      {state.kind === "error" && <p role="alert" className="text-sm text-destructive">{state.message}</p>}
      {actionMessage && <p role="alert" className="text-sm text-destructive">{actionMessage}</p>}
      {locator && (locator.mode !== "quote" || !quote) && <Button size="sm" variant="outline" disabled={sending || actionBlocked} onClick={() => void regenerate()}>{locator.mode === "quote" ? "恢复原报价" : "恢复原重生成动作"}</Button>}
      {locator?.mode === "quote" && quote && <div className="space-y-2 rounded-xl border p-3">
        <h3 className="text-sm font-medium">{locator.input.kind === "keyframe" ? "重新生成关键帧" : "重新生成脚本与分镜"}</h3>
        {locator.input.kind === "keyframe" && state.kind === "ready" && <p className="text-sm">{state.preview.keyframes.find(frame => frame.outputId === locator.input.outputId)?.title}</p>}
        {locator.input.kind === "script_and_storyboard" && <p className="text-sm">包含为新分镜自动重建的关键帧。</p>}
        <p className="text-sm">本次最多预占 {quote.maxCredits} 积分。报价有效至 <time dateTime={quote.expiresAt}>{new Date(quote.expiresAt).toLocaleString("zh-CN")}</time>。</p>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" disabled={sending || actionBlocked} onClick={() => void regenerate(undefined, false, true)}>确认报价并重新生成</Button>
          <Button size="sm" variant="outline" disabled={sending || actionBlocked} onClick={cancelQuote}>取消</Button>
        </div>
      </div>}
      {state.kind === "ready" && (
        <>
          <p role="status" className="text-sm text-muted-foreground">{state.preview.productionRequoteNeeded
            ? "关键帧已发布。采用产出并确认分镜后，在原任务状态核对剩余制作报价。"
            : state.preview.status === "ready" && !state.preview.productionConfirmable
            ? "脚本和关键帧已发布，当前阶段无法确认制作。"
            : messages[state.preview.status]}</p>
          {state.preview.regenerated && onAdopt && (
            <Button type="button" variant="outline" size="sm" onClick={() => onAdopt(state.preview.regenerated!)}>
              将重新生成的产出放入分镜草稿
            </Button>
          )}
          {state.preview.script && <div className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-medium">已发布脚本</h3>
              {canRegenerate && <Button type="button" variant="outline" size="sm" onClick={() => void regenerate({ kind: "script_and_storyboard", outputId: state.preview.script!.outputId })}>重新生成脚本与分镜</Button>}
            </div>
            <p className="whitespace-pre-wrap break-words rounded-xl bg-muted/40 p-3 text-sm">{state.preview.script.text}</p>
          </div>}
          {state.preview.keyframes.length > 0 && <div className="space-y-2">
            <h3 className="text-sm font-medium">已发布关键帧</h3>
            <ul className="grid gap-2 sm:grid-cols-2">
              {state.preview.keyframes.map(frame => <li key={frame.resultId} className="min-w-0 rounded-xl border p-3">
                <p className="break-words text-sm">{frame.title}</p>
                <p className="mt-1 break-all text-xs text-muted-foreground">文件版本 {frame.fileVersionId}</p>
                <StoryboardMediaPreview
                  path={marketingPreviewKeyframeUrl(workspaceId, projectId, taskId, frame.outputId)}
                  kind="image"
                  title={frame.title}
                  onAccessLost={refresh}
                />
                {(canRegenerate || canRequoteKeyframe) && <Button type="button" variant="outline" size="sm" onClick={() => void regenerate({ kind: "keyframe", outputId: frame.outputId }, Boolean(canRequoteKeyframe))}>{canRequoteKeyframe ? "获取此关键帧的重生成报价" : "重新生成此关键帧"}</Button>}
              </li>)}
            </ul>
          </div>}
        </>
      )}
    </section>
  )
}
