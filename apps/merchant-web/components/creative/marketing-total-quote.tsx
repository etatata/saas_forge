"use client"

import { ProductionProfileSource } from "./production-profile-source"

import { useEffect, useState, useSyncExternalStore } from "react"
import { Button } from "@/components/ui/button"
import { MarketingQuoteStore } from "../../../../packages/api-client/src/marketing-quote-store"
import { browserActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { useMerchantSessionScope } from "../auth/merchant-session-context"

const stageLabels: Record<string, string> = { script: "脚本与分镜", keyframe: "关键帧", video: "镜头视频", voice: "AI 配音" }
const unitLabels: Record<string, string> = { request: "次", call: "次", unit: "份", image: "张", shot: "个镜头", second: "秒", character: "字" }
const regenerationLabels: Record<string, string> = { script: "脚本", storyboard: "分镜", storyboardImage: "每张关键帧", voicePreview: "每段配音预览", shotVideo: "镜头视频" }

export function MarketingTotalQuoteCard({ workspaceId, projectId, taskId, inputReviewId, confirmationOnly = false, onPendingChange, onAccessLost }: { workspaceId: string; projectId: string; taskId: string; inputReviewId?: string; confirmationOnly?: boolean; onPendingChange?: (pending: boolean) => void;onAccessLost?:(error:unknown)=>boolean }) {
 const scope = useMerchantSessionScope()
 const [store] = useState(() => {
  const slot = inputReviewId ? ["quote", projectId, taskId, inputReviewId] : ["quote", projectId, taskId]
  return new MarketingQuoteStore(workspaceId, projectId, taskId, undefined, () => browserActionRecovery(scope, slot), onAccessLost, { confirmationOnly })
 })
 const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
 useEffect(() => {
  const notify = () => { const current = store.snapshot(); onPendingChange?.(current.busy || !!current.recovering || current.recoveryBlocked) }
  const off = store.subscribe(notify)
  notify(); void store.loadSummary()
  return () => { off(); store.dispose() }
 }, [store, onPendingChange])
 if (confirmationOnly && state.recovering !== "confirmation" && !state.receipt && !state.error) return null
 const summary = state.quote?.summary ?? state.summary
 return <section aria-label="营销总报价" className="space-y-4 rounded-2xl border p-5">
  <h2 className="font-semibold">{confirmationOnly ? "核对原确认结果" : "核对产出与总报价"}</h2>{summary&&<p className="text-sm text-muted-foreground">推广许可地域：{summary.licenseRegion??"旧请求未记录"}</p>}
  {!confirmationOnly && <p className="text-sm text-muted-foreground">本次上限来自该请求的已发布技能配置。先核对产出，再获取报价；确认总报价后才预占 Credits。</p>}
  {summary && <div className="space-y-3 rounded-xl bg-muted/40 p-4 text-sm">
   <ProductionProfileSource source={summary.productionProfile} /><dl className="grid grid-cols-2 gap-3 sm:grid-cols-3"><div><dt className="text-muted-foreground">成片规格</dt><dd>{summary.plan.aspectRatio} · {summary.plan.resolution}</dd></div><div><dt className="text-muted-foreground">总时长上限</dt><dd>{Number(summary.plan.durationMs) / 1000} 秒</dd></div><div><dt className="text-muted-foreground">镜头上限</dt><dd>{summary.plan.maxShots} 个</dd></div><div><dt className="text-muted-foreground">关键帧上限</dt><dd>{summary.plan.maxKeyframes} 张</dd></div><div><dt className="text-muted-foreground">配音方案</dt><dd>{summary.plan.voiceTierId ? `AI 配音，最多 ${summary.plan.maxVoiceCharacters} 字` : "不含 AI 配音，可使用已上传音轨"}</dd></div></dl>
   <p>本机合成及已上传音轨处理为总报价包含项，不另外收取 Credits。</p>
   {summary.sampleComposition && <p>成片超过 {summary.sampleComposition.maxDurationMs / 1000} 秒时，每个已确认分镜包含 {summary.sampleComposition.includedCompositions} 个本机样片。样片采用窗口内最长的完整镜头前缀，继续制作时按原文件版本复用样片镜头及适用旁白。</p>}
   <p className="text-muted-foreground">包含的重新生成次数：{Object.entries(summary.includedRegenerations).map(([key, count]) => `${regenerationLabels[key] ?? key} ${count} 次`).join("；")}。后续发布不改变本次报价约定。</p>
  </div>}
  {state.quote && <div className="space-y-3"><div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead><tr className="border-b"><th className="py-2">产出</th><th>计量上限</th><th>额度上限</th></tr></thead><tbody>{state.quote.lines.map(line => <tr key={line.key} className="border-b"><td className="py-2">{stageLabels[line.key] ?? line.key}</td><td>{line.maxQuantity} {unitLabels[line.unit] ?? line.unit}</td><td>{line.maxCredits} Credits</td></tr>)}</tbody></table></div><p className="text-sm">预计 <strong>{state.quote.estimateCredits}</strong>，最高 <strong>{state.quote.maxCredits} Credits</strong>；有效至 {new Date(state.quote.expiresAt).toLocaleString("zh-CN")}。</p><p className="text-xs text-muted-foreground">本次一次确认总预算。后续在上限内确认分镜并制作不再单独报价；超出部分另行确认增量报价。</p></div>}
  {state.error && <p role="alert" className="text-sm text-destructive">{state.error}</p>}
  {state.busy && <p role="status" className="text-sm text-muted-foreground">正在核对或恢复本次请求…</p>}
  {!state.receipt && <div className="flex flex-wrap gap-3">
   {!state.quote && (summary || state.recovering === "quote") && <Button disabled={state.busy || state.recoveryBlocked} onClick={() => void store.requestQuote()}>{state.recovering === "quote" ? "按原请求恢复总报价" : "已核对产出，获取总报价"}</Button>}
   {(state.quote || state.recovering === "confirmation") && <Button disabled={state.busy || state.recoveryBlocked} onClick={() => void store.confirm()}>{state.recovering === "confirmation" || state.quote?.status === "confirmed" ? "恢复总报价确认结果" : `确认总报价并预占 ${state.quote?.maxCredits} Credits`}</Button>}
   {!confirmationOnly && !state.recovering && <Button variant="outline" disabled={state.busy || state.recoveryBlocked} onClick={() => void store.loadSummary()}>重新读取产出摘要</Button>}
  </div>}
  {state.receipt && <p role="status" className="rounded-lg bg-muted p-3 text-sm">总报价已确认或恢复，阶段命令已提交。可前往项目分镜查看后续结果；提交回执不表示已生成完成。</p>}
 </section>
}
