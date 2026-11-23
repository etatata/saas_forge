import type { WorkReviewVersion } from "../../../../packages/api-client/src/works"

const labels = {
  pending: "等待核验",
  succeeded: "技术完成",
  failed: "技术失败",
  unknown: "尚无审核结论",
  passed: "通过",
  rejected: "未通过",
  unavailable: "审核暂不可用",
  unreviewed: "待复核",
  defect: "发现缺陷",
  unaccepted: "尚未接受",
  accepted: "已接受",
  needs_repair: "需要修复",
  declined: "已拒绝",
}

export function WorkReviewAxes({ work }: { work: WorkReviewVersion }) {
  return (
    <dl className="divide-y text-sm">
      <Axis title="技术完成" value={work.technical === "pending" && !work.file ? "暂无作品文件" : labels[work.technical]} />
      <Axis title="内容审核" value={`机器：${labels[work.machineReview]} · 人工：${labels[work.manualReview]}`} />
      <Axis title="商业质量" value={labels[work.quality]} />
      <Axis title="用户接受" value={labels[work.acceptance]} />
    </dl>
  )
}

function Axis({ title, value }: { title: string; value: string }) {
  return (
    <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2">
      <dt className="font-medium">{title}</dt>
      <dd className="text-muted-foreground">{value}</dd>
    </div>
  )
}
