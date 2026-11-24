import type { components } from "../../../../packages/api-client/src/schema"

export function ProductionProfileSource({ source }: { source?: components["schemas"]["ProductionProfileSource"] | null }) {
  if (!source) return null
  return <div aria-label="制作规范来源" className="space-y-1 text-sm"><p>制作规范：{source.profile.name}</p><p className="break-all text-xs text-muted-foreground">技能版本 {source.skillVersionId} · 规范摘要 {source.digest}</p></div>
}
