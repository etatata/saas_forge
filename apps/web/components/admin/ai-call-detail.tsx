"use client"

import { adminLocalePath } from "@/lib/admin-locale"

import Link from "next/link"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminAICallDetail } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { AICallCosts } from "./ai-call-costs"
import { Detail, Empty, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

const directionLabels: Record<AdminAICallDetail["evidence"]["items"][number]["direction"], string> = {
  request: "aiCalls.direction.request", response: "aiCalls.direction.response", poll: "aiCalls.direction.poll", callback: "aiCalls.direction.callback", retrieval: "aiCalls.direction.retrieval", result: "aiCalls.direction.result",
}
const statusLabels: Record<AdminAICallDetail["attempt"]["status"], string> = {
  accepted: "aiCalls.providerStatus.accepted", unknown: "aiCalls.providerStatus.unknown", succeeded: "aiCalls.providerStatus.succeeded", failed: "aiCalls.providerStatus.failed", rejected: "aiCalls.providerStatus.rejected",
}
const transportLabels = { prepared: "aiCalls.transport.prepared", response_received: "aiCalls.transport.responseReceived", transport_failed: "aiCalls.transport.failed" }
const captureLabels = { capture_failed: "aiCalls.capture.failed", complete: "aiCalls.capture.complete", too_large: "aiCalls.capture.tooLarge", truncated: "aiCalls.capture.truncated" }
const payloadLabels = { no_body: "aiCalls.payload.noBody" }
const permission = "ai_call.read"

export function AICallDetailPage({ attemptId, workspaceId, callListFilters, costContext }: {
  attemptId: string; workspaceId: string; callListFilters: string; costContext: string
}) {
  const { permissions } = useAdminSession()
  const { locale, t } = useAdminCopy()
  const allowed = permissions.includes(permission)
  const [history, setHistory] = useState<string[]>([])
  const after = history.at(-1) ?? null
  const detail = useConsoleLoad(allowed ? signal => adminConsoleAPI.aiCallDetail(attemptId, workspaceId, after, signal) : null,
    JSON.stringify([attemptId, workspaceId, after]))
  if (!allowed) return <Forbidden permission={permission} />

  return <div className="space-y-5">
    {callListFilters && <Link className="text-sm text-primary underline" href={`${adminLocalePath(locale, "ai-calls")}?${callListFilters}`}>{t("aiCalls.backToList")}</Link>}
    <h1 className="text-2xl font-semibold">{t("aiCalls.detailTitle")}</h1>
    <LoadState state={detail.state} permission={permission} onRetry={detail.reload}>{({ attempt, evidence }) => <>
      <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-3">
        <Detail label={t("aiCalls.attemptId")}>{attempt.id}</Detail>
        <Detail label={t("aiCalls.workspaceId")}>{attempt.workspaceId}</Detail>
        <Detail label={t("aiCalls.jobId")}>{attempt.jobId}</Detail>
        <Detail label={t("aiCalls.jobAttemptNumber")}>{attempt.number}</Detail>
        <Detail label={t("aiCalls.capability")}>{attempt.capability}</Detail>
        <Detail label={t("aiCalls.providerAndModel")}>{attempt.provider} · {attempt.model}</Detail>
        <Detail label={t("aiCalls.submittedAt")}>{attempt.submittedAt ? formatTime(attempt.submittedAt, locale) : t("aiCalls.missingTransportTime")}</Detail>
        <Detail label={t("aiCalls.currentStatus")}>{t(statusLabels[attempt.status])}</Detail>
      </dl>
      <section className="space-y-3" aria-label={t("aiCalls.evidence")}>
        <div className="flex items-center justify-between gap-2">
          <h2 className="font-semibold">{t("aiCalls.evidence")}</h2>
          <Button type="button" variant="outline" size="sm" onClick={detail.reload}>{t("aiCalls.refresh")}</Button>
        </div>
        {evidence.items.length === 0 ? <Empty>{t("aiCalls.emptyEvidence")}</Empty> : <ol className="space-y-3">
          {evidence.items.map(item => <li key={item.id} className="space-y-2 rounded-xl border p-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <strong>{t(directionLabels[item.direction])} #{item.sequence}</strong>
              <time className="text-muted-foreground" dateTime={item.observedAt}>{formatTime(item.observedAt, locale)}</time>
            </div>
            <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              <Detail label={t("aiCalls.evidenceId")}>{item.id}</Detail>
              {item.transportState && <Detail label={t("aiCalls.transportState")}>{t(transportLabels[item.transportState])}</Detail>}
              {item.httpStatus && <Detail label={t("aiCalls.httpStatus")}>{item.httpStatus}</Detail>}
              {item.providerState && <Detail label={t("aiCalls.providerState")}>{item.providerState}</Detail>}
              {item.model && <Detail label={t("aiCalls.actualModel")}>{item.model}</Detail>}
              {item.resolution && <Detail label={t("aiCalls.resolution")}>{item.resolution}</Detail>}
              {item.durationSeconds && <Detail label={t("aiCalls.duration")}>{item.durationSeconds}</Detail>}
              {item.direction === "request" && <>
                <Detail label={t("aiCalls.prompt")}>{item.promptPresent ? t("aiCalls.provided") : t("aiCalls.notProvided")}</Detail>
                <Detail label={t("aiCalls.mediaCount")}>{item.mediaCount}</Detail>
                <Detail label={t("aiCalls.watermark")}>{item.watermark ? t("aiCalls.enabled") : t("aiCalls.disabled")}</Detail>
              </>}
              <Detail label={t("aiCalls.securityMetadata")}>{item.metadataBytes} {t("aiCalls.bytes")}</Detail>
              <Detail label={t("aiCalls.captureState")}>{item.metadataCaptureStates
                ? item.metadataCaptureStates.map(state => t(captureLabels[state])).join(locale === "en-US" ? ", " : "、") || t("aiCalls.noIndependentCapture")
                : t("aiCalls.captureUnavailable")}</Detail>
              <Detail label={t("aiCalls.bodyState")}>{t(payloadLabels[item.payloadState])}</Detail>
            </dl>
          </li>)}
        </ol>}
        <div className="flex gap-2">
          {history.length > 0 && <Button type="button" variant="outline" size="sm" onClick={() => setHistory(current => current.slice(0, -1))}>{t("aiCalls.previousPage")}</Button>}
          <NextEvidencePage cursor={evidence.nextSequence} onNext={cursor => setHistory(current => [...current, cursor])} />
        </div>
      </section>
    </>}</LoadState>
    <AICallCosts attemptId={attemptId} workspaceId={workspaceId} context={costContext} allowed={permissions.includes("cost.read")} />
  </div>
}

function NextEvidencePage({ cursor, onNext }: { cursor: string | null; onNext: (value: string) => void }) {
  const { t } = useAdminCopy()
  if (!cursor) return null
  return <Button type="button" variant="outline" size="sm" onClick={() => onNext(cursor)}>{t("aiCalls.nextPage")}</Button>
}
