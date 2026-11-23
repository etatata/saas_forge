import { useEffect, useRef } from "react"
import { Button } from "@/components/ui/button"
import type { WorkInspectionView } from "../../../../packages/api-client/src/works"

type InspectionWindow = NonNullable<WorkInspectionView["window"]>
type Report = WorkInspectionView["evidence"][number]

const checkNames: Record<keyof Report["checks"], string> = {
  product: "商品", captions: "字幕", sync: "音画同步", composition: "构图", sound: "声音", style: "制作规范",
}
const checkStates = { passed: "通过", defect: "发现缺陷", unchecked: "待检查" }
export const formatInspectionRange = (start: number, end: number) => `${start / 1000}–${end / 1000} 秒`

function missingRanges(reports: Report[], durationMs: number) {
  const gaps: { start: number; end: number }[] = []
  let coveredEnd = 0
  for (const report of reports.toSorted((a, b) => a.startMs - b.startMs)) {
    if (report.startMs > coveredEnd) gaps.push({ start: coveredEnd, end: report.startMs })
    coveredEnd = Math.max(coveredEnd, report.endMs)
  }
  if (coveredEnd < durationMs) gaps.push({ start: coveredEnd, end: durationMs })
  return gaps
}

export function WorkInspectionCoverage({ inspection, sample, canPlay, onLocate }: {
  inspection: WorkInspectionView | null
  sample: boolean
  canPlay: boolean
  onLocate: (window: InspectionWindow) => void
}) {
  const section = useRef<HTMLElement>(null)
  useEffect(() => {
    if (location.hash === "#inspection-coverage") section.current?.focus()
  }, [])
  const window = inspection?.window
  const duration = inspection?.durationMs
  const linked = inspection?.qualityEvidence
  const evidence = inspection?.evidence ?? []
  const reports = linked ? [linked, ...evidence.filter(report => report.id !== linked.id)] : evidence
  const gaps = duration && reports.length ? missingRanges(reports, duration) : []
  const truncated = evidence.length === 20
  return (
    <section ref={section} id="inspection-coverage" tabIndex={-1} aria-labelledby="inspection-coverage-title" className="space-y-4 rounded-2xl border bg-card p-5 text-sm">
      <h2 id="inspection-coverage-title" className="text-lg font-semibold">检查覆盖与证据</h2>
      {!inspection && <p role="status">暂时无法读取检查证据，请刷新复核状态。</p>}
      {inspection?.status === "pending_output" && <p>作品等待可核验的输出。</p>}
      {inspection?.status === "source_unavailable" && <p>此版本没有可核验的检查范围。</p>}
      {inspection?.status === "no_complete_shot" && <p>目标时长内没有完整镜头可供区间复核。</p>}
      {window && <p className="font-medium">{sample ? "样片检查窗口" : window.full ? "全片检查窗口" : "检查窗口"} {formatInspectionRange(window.startMs, window.endMs)}</p>}
      {duration && reports.length === 0 && <p className="text-muted-foreground">此版本尚无已登记的检查结果。</p>}
      {gaps.map(({ start, end }) => <p key={start} className="font-medium">{formatInspectionRange(start, end)}{truncated ? "不在近期记录中" : "待检查"}</p>)}
      {inspection && (
        <details className="space-y-2 text-muted-foreground">
          <summary className="cursor-pointer">制作规范与检查策略</summary>
          <dl className="space-y-2 break-all">
            <div><dt className="font-medium">作品规格摘要</dt><dd>{inspection.specDigest}</dd></div>
            <div><dt className="font-medium">制作规范摘要</dt><dd>{inspection.profileDigest ?? "此版本未记录冻结规范"}</dd></div>
            {inspection.policyRef && <div><dt className="font-medium">检查策略</dt><dd>{inspection.policyRef}</dd></div>}
          </dl>
        </details>
      )}
      {reports.length > 0 && (
        <ul className="space-y-3" aria-label="已登记检查区间">
          {reports.map(report => {
            const range = formatInspectionRange(report.startMs, report.endMs)
            return (
              <li key={report.id} className="space-y-3 rounded-xl border p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="font-medium">{range}{report.id === linked?.id ? " · 关联商业质量结论" : ""}</h3>
                  {canPlay && duration && report.endMs <= duration && (
                    <Button variant="outline" size="sm" onClick={() => onLocate({ startMs: report.startMs, endMs: report.endMs, full: report.startMs === 0 && report.endMs === duration })}>
                      定位至 {range}
                    </Button>
                  )}
                </div>
                <ul className="grid grid-cols-2 gap-x-4 gap-y-1 text-muted-foreground">
                  {Object.entries(checkNames).map(([key, name]) => (
                    <li key={key}>{name}：{checkStates[report.checks[key as keyof Report["checks"]]]}</li>
                  ))}
                </ul>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
