"use client"
import { NativeSelect } from "@/components/ui/native-select"
import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { formatTime, useAdminCopy, useStepUp } from "./console-kit"
import {
  platformConfigAPI,
  storageCutoverAPI,
  type StorageCutoverStatus,
  type StorageCutoverAction,
  type PlatformConfigVersion,
} from "../../../../packages/api-client/src/platform-config"

const en = {
  title: "Project file storage",
  candidate: "Candidate revision",
  choose: "Select a revision",
  reason: "Audit reason",
  phase: "Maintenance phase",
  active: "Active",
  draining: "Draining",
  confirmed: "Copy confirmed",
  source: "Active revision",
  target: "Target revision",
  operations: "In-flight operations",
  uploads: "Open uploads",
  latest: "Latest signed expiry",
  probeStatus: "Candidate probe",
  passed: "Passed",
  failed: "Failed",
  cleanup_failed: "Cleanup failed",
  none: "No probe",
  expires: "Probe expires",
  refresh: "Refresh status",
  probe: "Probe candidate",
  open: "Open maintenance",
  cancel: "Cancel maintenance",
  confirm: "Confirm manual copy",
  publish: "Publish candidate",
  rollback: "Roll back to revision",
  copy: "After transfers stop, reconcile files and deletions in the target before confirming.",
  error:
    "The operation did not complete. Refresh the status and check the candidate or permissions.",
  done: "Operation completed.",
}
const zh: Record<keyof typeof en, string> = {
  title: "项目文件存储",
  candidate: "候选版本",
  choose: "选择版本",
  reason: "审计原因",
  phase: "维护阶段",
  active: "运行中",
  draining: "排空中",
  confirmed: "复制已确认",
  source: "生效版本",
  target: "目标版本",
  operations: "在途操作",
  uploads: "未完成上传",
  latest: "签名最晚到期",
  probeStatus: "候选探测",
  passed: "通过",
  failed: "失败",
  cleanup_failed: "清理失败",
  none: "尚未探测",
  expires: "探测有效期",
  refresh: "刷新状态",
  probe: "探测候选版本",
  open: "开启维护",
  cancel: "取消维护",
  confirm: "确认手动复制完成",
  publish: "发布候选版本",
  rollback: "回退到此版本",
  copy: "等待在途传输结束，并核对目标中的文件和删除记录后再确认。",
  error: "操作未完成，请刷新状态并核对候选配置或权限。",
  done: "操作已完成。",
}
const words = (locale: string) => (locale === "en-US" ? en : zh)

export function StorageFacts({
  locale,
  status,
}: {
  locale: string
  status: StorageCutoverStatus
}) {
  const t = words(locale)
  const fields = [
    [t.phase, t[status.phase]],
    [t.source, status.sourceRevision],
    [t.target, status.targetRevision],
    [t.operations, status.pendingOperations],
    [t.uploads, status.pendingUploads],
    [t.latest, formatTime(status.lastSignedExpiry, locale)],
    [t.probeStatus, status.probe ? t[status.probe.status] : t.none],
    [t.expires, formatTime(status.probe?.expiresAt, locale)],
  ]
  return (
    <dl className="grid gap-3 sm:grid-cols-2">
      {fields.map(([k, v]) => (
        <div key={k}>
          <dt className="text-sm text-muted-foreground">{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  )
}

export function StorageCutover({
  versions,
  canWrite,
  reload,
}: {
  versions: PlatformConfigVersion[]
  canWrite: boolean
  reload: () => Promise<void>
}) {
  const { locale } = useAdminCopy()
  const t = words(locale)
  const [candidate, select] = useState(0),
    [status, show] = useState<StorageCutoverStatus | null>(null),
    [reason, explain] = useState(""),
    [busy, pending] = useState(false),
    [error, fail] = useState(false),
    [notice, announce] = useState(false),
    [round, refresh] = useState(0)
  const [checkedAt, setCheckedAt] = useState(0)
  const step = useStepUp()
  const intent = useRef<{ request: string; key: string } | null>(null)
  useEffect(() => {
    const controller = new AbortController()

    void storageCutoverAPI
      .status(candidate, controller.signal)
      .then((v) => {
        if (!controller.signal.aborted) {
          show(v)
          setCheckedAt(Date.now())
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) fail(true)
      })
    return () => controller.abort()
  }, [candidate, round])
  const candidates = versions.filter(
    (v) => v.revision !== status?.sourceRevision
  )
  const pick = versions.find((v) => v.revision === candidate)
  const actionsBlocked = busy || !reason.trim() || !candidate || !status
  const valid =
    status?.probe?.status === "passed" &&
    status.probe.revision === candidate &&
    Date.parse(status.probe.expiresAt) > checkedAt
  const drained =
    status?.phase === "draining" &&
    status.targetRevision === candidate &&
    !status.pendingOperations &&
    !status.pendingUploads &&
    (!status.lastSignedExpiry ||
      Date.parse(status.lastSignedExpiry) <= checkedAt)
  async function act(action: StorageCutoverAction | "publish" | "rollback") {
    if (actionsBlocked || !canWrite || !status) return
    const request = JSON.stringify([
      action,
      candidate,
      status.sourceRevision,
      reason,
    ])
    if (intent.current?.request !== request)
      intent.current = { request, key: crypto.randomUUID() }
    const key = intent.current.key
    pending(true)
    fail(false)
    announce(false)
    try {
      if (action === "publish" || action === "rollback") {
        await step.run(() =>
          platformConfigAPI[action](
            "storage",
            candidate,
            status.sourceRevision,
            reason,
            key
          )
        )
        await reload()
        select(0)
      } else {
        const next = await step.run(() =>
          storageCutoverAPI.change(
            action,
            {
              revision: candidate,
              expectedRevision: status.sourceRevision,
              reason,
            },
            key
          )
        )
        show(next)
        setCheckedAt(Date.now())
      }
      intent.current = null
      announce(true)
    } catch {
      fail(true)
      refresh((v) => v + 1)
    } finally {
      pending(false)
    }
  }
  return (
    <section aria-label={t.title} className="space-y-4 rounded-xl border p-5">
      <h2 className="font-semibold">{t.title}</h2>
      <div className="flex flex-wrap items-center gap-3">
        <label>
          {t.candidate}{" "}
          <NativeSelect
            value={candidate}
            disabled={busy}
            onChange={(e) => {
              select(Number(e.target.value))
              show(null)
              fail(false)
              announce(false)
            }}
          >
            <option value={0}>{t.choose}</option>
            {candidates.map((v) => (
              <option key={v.revision} value={v.revision}>
                {v.revision}
              </option>
            ))}
          </NativeSelect>
        </label>
        <Button
          variant="outline"
          disabled={busy}
          onClick={() => refresh((v) => v + 1)}
        >
          {t.refresh}
        </Button>
      </div>
      {status && <StorageFacts locale={locale} status={status} />}
      {canWrite && (
        <>
          <label className="grid gap-1">
            {t.reason}
            <input
              className="rounded border bg-background px-2 py-1"
              maxLength={500}
              value={reason}
              onChange={(e) => explain(e.target.value)}
            />
          </label>
          {status?.phase === "draining" && <p>{t.copy}</p>}
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              disabled={actionsBlocked}
              onClick={() => void act("probe")}
            >
              {t.probe}
            </Button>
            {status?.phase === "active" && status.sourceRevision > 0 && (
              <Button
                disabled={actionsBlocked || !valid}
                onClick={() => void act("maintenance/open")}
              >
                {t.open}
              </Button>
            )}
            {status &&
              status.phase !== "active" &&
              status.targetRevision === candidate && (
                <Button
                  variant="outline"
                  disabled={actionsBlocked}
                  onClick={() => void act("maintenance/cancel")}
                >
                  {t.cancel}
                </Button>
              )}
            {status?.phase === "draining" && (
              <Button
                disabled={actionsBlocked || !drained}
                onClick={() => void act("maintenance/confirm")}
              >
                {t.confirm}
              </Button>
            )}
            {pick && (
              <Button
                disabled={
                  actionsBlocked ||
                  !valid ||
                  !(
                    status?.sourceRevision === 0 ||
                    (status?.phase === "confirmed" &&
                      status.targetRevision === candidate)
                  )
                }
                onClick={() =>
                  void act(pick.state === "draft" ? "publish" : "rollback")
                }
              >
                {pick.state === "draft" ? t.publish : t.rollback}
              </Button>
            )}
          </div>
        </>
      )}
      {error && <p role="alert">{t.error}</p>}
      {notice && <p role="status">{t.done}</p>}
      {step.dialog}
    </section>
  )
}
