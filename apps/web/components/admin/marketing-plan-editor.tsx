"use client"

import type { components } from "../../../../packages/api-client/src/schema"
import { marketingPlanTierOptions } from "../../../../packages/api-client/src/marketing-plan-tiers"
import { tierPricingAPI } from "../../../../packages/api-client/src/tier-pricing"
import { Input } from "@/components/ui/input"
import { LoadState, useConsoleLoad } from "./console-kit"

type Plan = components["schemas"]["MarketingPlan"]
export function MarketingPlanEditor({ value, capabilities, disabled, onChange }: { value: Plan | null | undefined; capabilities: string[]; disabled: boolean; onChange(value: Plan | null): void }) {
 const tiers = useConsoleLoad(signal => tierPricingAPI.list(signal), "skill-marketing-plan-tiers")
 const plan = value
 const change = (patch: Partial<Plan>) => { if (plan) onChange({ ...plan, ...patch }) }
 return <fieldset disabled={disabled} className="space-y-4 rounded-xl border p-5"><legend className="px-2 font-semibold">首次总报价的产出上限</legend>
  <p className="text-sm text-muted-foreground">配置随技能版本发布，供用户核对后获取总报价。金额取已发布档位价格；已有请求和报价保留原版本。启用配置后需填写完整内容再保存。</p>
  <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={!!plan} onChange={event => onChange(event.target.checked ? { aspectRatio: "9:16", resolution: "720p", durationMs: "", maxShots: 0, maxKeyframes: 0, maxVoiceCharacters: 0, scriptTierId: "", keyframeTierId: "", videoTierId: "", voiceTierId: null } : null)} />为此版本配置营销总报价</label>
  {plan && <>
   <div className="grid gap-4 sm:grid-cols-2"><label className="grid gap-2 text-sm">成片比例<select className="rounded-lg border bg-background p-2" value={plan.aspectRatio} onChange={event => change({ aspectRatio: event.target.value as Plan["aspectRatio"] })}>{["9:16", "16:9", "1:1"].map(v => <option key={v}>{v}</option>)}</select></label>
    <label className="grid gap-2 text-sm">分辨率<select className="rounded-lg border bg-background p-2" value={plan.resolution} onChange={event => change({ resolution: event.target.value as Plan["resolution"] })}>{["720p", "1080p"].map(v => <option key={v}>{v}</option>)}</select></label>
    <label className="grid gap-2 text-sm">总时长上限（秒）<Input type="number" required min="0.001" max="600" step="0.001" value={plan.durationMs ? Number(plan.durationMs) / 1000 : ""} onChange={event => change({ durationMs: event.target.value ? String(Math.round(Number(event.target.value) * 1000)) : "" })} /></label>
    <label className="grid gap-2 text-sm">最多镜头数<Input type="number" required min="1" max="200" value={plan.maxShots || ""} onChange={event => change({ maxShots: Number(event.target.value) })} /></label>
    <label className="grid gap-2 text-sm">最多关键帧数<Input type="number" required min="1" max="600" value={plan.maxKeyframes || ""} onChange={event => change({ maxKeyframes: Number(event.target.value) })} /></label>
    <label className="grid gap-2 text-sm">配音方式<select className="rounded-lg border bg-background p-2" value={plan.voiceTierId === null ? "uploaded" : "generated"} onChange={event => change(event.target.value === "uploaded" ? { voiceTierId: null, maxVoiceCharacters: 0 } : { voiceTierId: "" })}><option value="uploaded">不含 AI 配音，可使用已上传音轨</option><option value="generated">AI 配音，纳入总报价</option></select></label>
    {plan.voiceTierId !== null && <label className="grid gap-2 text-sm">配音字数上限<Input type="number" required min="1" max="800000" value={plan.maxVoiceCharacters || ""} onChange={event => change({ maxVoiceCharacters: Number(event.target.value) })} /></label>}
   </div>
   <LoadState state={tiers.state} permission="catalog.read" onRetry={tiers.reload}>{items => {
    const selections = [{ field: "scriptTierId", stage: "script", label: "脚本能力档位" }, { field: "keyframeTierId", stage: "keyframe", label: "关键帧能力档位" }, { field: "videoTierId", stage: "video", label: "镜头能力档位" }, ...(plan.voiceTierId !== null ? [{ field: "voiceTierId", stage: "voice" as const, label: "配音能力档位" }] : [])] as const
    return <div className="grid gap-4 sm:grid-cols-2">{selections.map(({ field, stage, label }) => {
     const selected = plan[field as keyof Plan] as string
     const available = marketingPlanTierOptions(stage, capabilities, items)
     return <label key={field} className="grid gap-2 text-sm">{label}<select required className="rounded-lg border bg-background p-2" value={selected} onChange={event => change({ [field]: event.target.value })}><option value="">请选择已发布档位</option>{selected && !available.some(item => item.tierId === selected) && <option value={selected}>原档位不可用，请重新选择</option>}{available.map(item => <option key={item.tierId} value={item.tierId}>{item.draft.capabilityName} · {item.draft.tierName}（{item.draft.unit}）</option>)}</select></label>
    })}<p className="text-xs text-muted-foreground sm:col-span-2">只列出已勾选且属于对应阶段、计量单位适用的发布档位；路由、价格和规格仍由服务端在发布时校验。本机合成与上传音轨处理不单独配置收费档位。</p></div>
   }}</LoadState>
  </>}
 </fieldset>
}
