import type { ProfileProject } from "../../../../packages/api-client/src/profiles"

const stages: Record<string, string> = { script: "脚本", storyboard: "分镜", production: "分镜制作", keyframe: "关键帧", audio: "音轨" }
export function ProjectQuoteReview({ review, preview = false }: { review: ProfileProject["quoteReview"] | null; preview?: boolean }) {
  if (!review) return null
  if (review.status === "checked" && review.scopes.length === 0) return null
  return <section aria-label={preview ? "采纳后的报价影响" : "当前报价影响"} className="space-y-2 rounded-lg border p-3 text-sm">
    <h3 className="font-medium">{preview ? "采纳后的报价影响" : "当前报价影响"}</h3>
    {review.status !== "checked" && <p>部分历史报价无法核验当前关联，请重新核对对应请求；此提示不授予费用确认。</p>}
    {review.scopes.length > 0 && <ul className="list-disc space-y-2 pl-5">{review.scopes.map(scope => <li key={`${scope.videoTaskId}:${scope.kind}:${scope.quoteId}`}>
      <span>请求 {scope.requestId.slice(0, 8)} · {stages[scope.stage] ?? "制作阶段"}{scope.kind === "marketing_increment" ? "增量" : ""}</span>
      {scope.reasons.includes("project_revision") && <p>资料修订已变化，请按新输入重新核对报价。</p>}
      {scope.reasons.includes("expired") && <p>报价已过期，请重新报价。</p>}
    </li>)}</ul>}
    <p className="text-xs text-muted-foreground">重新核对只影响对应范围，已成功确认的原执行和额度事实保留；制作与费用确认仍须分别校验。</p>
  </section>
}
