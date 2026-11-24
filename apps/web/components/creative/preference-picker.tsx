"use client"

import { cycleDialogFocus } from "@/components/ui/dialog-focus"
import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type RefObject } from "react"
import { Check, CircleAlert, LoaderCircle, SlidersHorizontal, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PreferenceSupportStore, type PreferenceSupportState } from "../../../../packages/api-client/src/creative-preference-store"
import { defaultPreferences, evaluatePreferences, preferenceFields, preferenceLabels, preferenceMatrix, type PreferenceChoices, type PreferenceConflict, type PreferenceEvaluation, type PreferenceValues } from "../../../../packages/api-client/src/creative-preferences"

type PreferencePickerProps = { triggerRef?: RefObject<HTMLButtonElement | null>; workspaceId: string; skillVersionId: string | null; prompt: string; value: Record<string, unknown>; productionProfileKey?: string; onChange: (value: Record<string, unknown>, profile: { productionProfileKey?: string; skillVersionId: string | null }) => void }
const sourceLabels = { prompt: "来自提示词", explicit: "来自手动选择", recommended: "来自已发布推荐", unknown: "等待配置核对" }
const optionLabel = (value: string) => value === "auto" ? "智能" : value === "smart_duration" ? "智能时长" : /^\d+(?:\.\d+)?s$/.test(value) ? `${value.slice(0, -1)} 秒` : value

function savedReview(value: Record<string, unknown>): { supportDigest?: string; conflicts?: PreferenceChoices } {
  const review = value._review
  if (!review || typeof review !== "object" || Array.isArray(review)) return {}
  const raw = review as Record<string, unknown>
  if (typeof raw.supportDigest !== "string" || !/^[0-9a-f]{64}$/.test(raw.supportDigest)) return {}
  const conflicts: PreferenceChoices = {}
  if (raw.conflicts && typeof raw.conflicts === "object" && !Array.isArray(raw.conflicts)) {
    for (const field of preferenceFields) {
      const choice = (raw.conflicts as Record<string, unknown>)[field]
      if (choice && typeof choice === "object" && "described" in choice && "selected" in choice && typeof choice.described === "string" && typeof choice.selected === "string") conflicts[field] = { described: choice.described, selected: choice.selected }
    }
  }
  return { supportDigest: raw.supportDigest, conflicts }
}

export function PreferenceSummary({ supportState, prompt, value, reviewed }: { supportState: PreferenceSupportState; prompt: string; value: Record<string, unknown>; reviewed: boolean }) {
  const explicit: PreferenceValues = {}
  for (const field of preferenceFields) if (value[field] !== undefined) explicit[field] = typeof value[field] === "string" ? value[field] : "未识别的原候选"
  const evaluation = evaluatePreferences({ prompt, explicit, matrix: preferenceMatrix(supportState.support), resolutions: savedReview(value).conflicts })
  return <div aria-label="规格与来源" className="space-y-1"><p>{reviewed && evaluation.canApply ? "已核对规格" : "待核对规格候选"}</p>{preferenceFields.map(field => <p key={field}>{preferenceLabels[field]}：{optionLabel(evaluation.preferences[field])} · {sourceLabels[evaluation.sources[field]]}</p>)}{supportState.support && <p className="text-xs text-muted-foreground">来源技能版本 {supportState.support.skillVersionId.slice(0, 8)}</p>}</div>
}

type PanelProps = { productionProfileKey?: string; onProfileChange?: (key: string) => void; supportState: PreferenceSupportState; evaluation: PreferenceEvaluation; candidates: PreferenceValues; onUpdate: (field: string, value: string) => void; onResolve: (conflict: PreferenceConflict) => void; onRetry: () => void; onRecheck: () => void; onClose: () => void; onApply: () => void; onSaveDraft: () => void }
export function PreferencePanel({ supportState: state, evaluation, candidates, onUpdate, onResolve, onRetry, onRecheck, onClose, onApply, onSaveDraft, productionProfileKey = "", onProfileChange }: PanelProps) {
  const matrix = preferenceMatrix(state.support)
  const profileKnown = !productionProfileKey || Boolean(state.productionProfiles?.some(profile => profile.key === productionProfileKey))
  const canApply = profileKnown && evaluation.canApply && !state.loading && !state.error && !state.versionChanged
  if (state.accessLost) return <section className="space-y-4 p-6"><h2 id="creative-preference-title" className="text-xl font-semibold">规格设置</h2><p role="alert" className="text-sm">{state.error}</p><Button type="button" variant="outline" onClick={onClose}>关闭并返回工作空间</Button></section>
  return <section className="space-y-5 p-6">
    <header className="flex items-start justify-between gap-4"><div><h2 id="creative-preference-title" className="text-xl font-semibold">规格设置</h2><p className="mt-2 text-sm text-muted-foreground">{state.loading ? "正在读取当前技能支持配置…" : state.error ? "支持配置读取失败" : state.support?.status === "supported" ? `${state.skillName} · 已读取当前支持配置` : "支持范围尚未核验"}</p>{state.support && <p className="mt-1 text-xs text-muted-foreground">已发布技能版本 {state.support.skillVersionId.slice(0, 8)}</p>}</div><Button type="button" variant="ghost" size="icon" aria-label="关闭 Preference" onClick={onClose}><X /></Button></header>
    {state.loading && <p role="status" className="flex items-center gap-2 text-sm"><LoaderCircle className="size-4 animate-spin" />读取期间保留候选，暂不能应用有效规格。</p>}
    {!state.loading && (state.error || !evaluation.supportKnown) && <div role="alert" className="space-y-2 rounded-xl border bg-muted/40 p-4 text-sm"><p>{state.error || "当前支持配置未知或不可用；候选已保留，不能视为已发布支持。"}</p><Button type="button" variant="outline" onClick={onRetry}>重试读取支持配置</Button></div>}
    {state.versionChanged && <div role="alert" className="space-y-2 rounded-xl border border-amber-500/40 bg-amber-50/60 p-4 text-sm"><p>支持配置版本已变化，请重新核对当前选择。</p><Button type="button" variant="outline" onClick={onRecheck}>重新核对当前版本</Button></div>}
    <section className="space-y-2 rounded-xl border p-4"><label className="grid gap-2 text-sm">制作规范<select aria-label="制作规范" className="rounded-lg border bg-background p-2" value={productionProfileKey} disabled={state.loading || Boolean(state.error) || !state.support || !onProfileChange} onChange={event => onProfileChange?.(event.target.value)}><option value="">使用此技能版本的默认规范</option>{state.productionProfiles?.map(profile => <option key={profile.key} value={profile.key}>{profile.name}</option>)}{!profileKnown && <option value={productionProfileKey}>保留的规范候选（当前版本不可用）</option>}</select></label>{state.productionProfiles?.length ? <p className="text-xs text-muted-foreground">{state.productionProfiles.find(profile => profile.key === productionProfileKey)?.name ?? state.productionProfiles[0].name} · 来自上述已发布技能版本。应用时保留精确版本来源。</p> : state.productionProfiles && <p className="text-xs text-muted-foreground">此技能版本未附带制作规范，沿用已有制作流程。</p>}{!profileKnown && <p role="alert" className="text-sm text-destructive">原规范在此技能版本不可用，请重新选择；候选不作为生成依据。</p>}</section>
    <p className="text-sm text-muted-foreground">智能选项使用已发布推荐；描述中的规格优先于智能值。手动选择与描述冲突时须明确采用哪一个。</p>
    <div className="space-y-4">{preferenceFields.map(field => {
      const value = candidates[field] ?? defaultPreferences()[field]
      const options = [...new Set([...(matrix?.supported[field] ?? [field === "duration" ? "smart_duration" : "auto"]), value])]
      return <label key={field} className="grid gap-2 text-sm"><span className="flex items-center justify-between gap-3"><span className="font-medium">{preferenceLabels[field]}</span><span className="text-xs text-muted-foreground">{sourceLabels[evaluation.sources[field]]}</span></span><select aria-label={preferenceLabels[field]} value={value} disabled={!matrix || state.loading || Boolean(state.error)} onChange={event => onUpdate(field, event.target.value)} className="rounded-lg border bg-background p-2">{options.map(option => <option key={option} value={option}>{optionLabel(option)}{matrix && !matrix.supported[field]?.includes(option) ? "（保留的候选，未支持）" : ""}</option>)}</select>{evaluation.supportKnown && <span className="text-xs text-muted-foreground">当前解析：{optionLabel(evaluation.preferences[field])}</span>}</label>
    })}</div>
    {evaluation.conflicts.length > 0 && <section aria-label="规格冲突与不支持" className="space-y-3 rounded-xl border border-amber-500/40 bg-amber-50/60 p-4"><h3 className="flex items-center gap-2 font-medium"><CircleAlert className="size-4" />{evaluation.conflicts.some(item => item.kind === "unsupported") ? "当前组合不支持，需明确改选" : "描述与手选冲突"}</h3>{evaluation.conflicts.map((conflict, index) => <div key={`${conflict.field}:${index}`} className="space-y-2 text-sm"><p>{conflict.message}</p><div className="flex flex-wrap gap-2">{conflict.kind === "conflict" && <><Button type="button" size="sm" variant="outline" onClick={() => onUpdate(conflict.field, conflict.promptValue!)}>采用描述 {optionLabel(conflict.promptValue!)}</Button><Button type="button" size="sm" variant={conflict.resolved ? "default" : "outline"} onClick={() => onResolve(conflict)}>保留选择 {optionLabel(conflict.value)}</Button></>}{conflict.options.filter(option => option !== candidates[conflict.field]).map(option => <Button key={option} type="button" size="sm" variant="outline" onClick={() => onUpdate(conflict.field, option)}>改为 {optionLabel(option)}</Button>)}</div></div>)}</section>}
    <p className="text-xs leading-6 text-muted-foreground">保存草稿仅保留候选，不应用为有效规格。应用设置只更新输入，不发送请求、不报价、不扣费。</p>
    <div className="flex flex-wrap justify-end gap-3"><Button type="button" variant="outline" onClick={onSaveDraft}>保存为未核对草稿</Button><Button type="button" variant="outline" onClick={onClose}>取消</Button><Button type="button" disabled={!canApply} onClick={onApply}><Check />应用设置</Button></div>
  </section>
}

export function PreferencePicker({ workspaceId, skillVersionId, prompt, value, productionProfileKey, onChange, triggerRef }: PreferencePickerProps) {
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<PreferenceValues>({})
  const [profileKey, setProfileKey] = useState(productionProfileKey ?? "")
  const [choices, setChoices] = useState<PreferenceChoices>({})
  const [store] = useState(() => new PreferenceSupportStore(workspaceId, skillVersionId))
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const dialog = useRef<HTMLDialogElement>(null)
  const localTrigger = useRef<HTMLButtonElement>(null)
  const trigger = triggerRef ?? localTrigger
  const originalCandidate = useRef<Record<string, unknown>>({})
  const matrix = useMemo(() => preferenceMatrix(state.support), [state.support])
  const evaluation = useMemo(() => evaluatePreferences({ prompt, explicit: draft, matrix, resolutions: choices }), [draft, prompt, matrix, choices])
  useEffect(() => () => store.dispose(), [store])
  useEffect(() => store.subscribe(() => { if (store.snapshot().accessLost) { originalCandidate.current = {}; setDraft({}); setChoices({}); setProfileKey("") } }), [store])
  useEffect(() => {
    if (open && !dialog.current?.open) {
      const next: PreferenceValues = {}
      originalCandidate.current = { ...value }
      delete originalCandidate.current._review
      for (const field of preferenceFields) if (value[field] !== undefined) next[field] = typeof value[field] === "string" ? value[field] : "未识别的原候选"
      const review = savedReview(value)
      setDraft(next)
      setProfileKey(productionProfileKey ?? "")
      setChoices(review.conflicts ?? {})
      dialog.current?.showModal()
      void store.start(review.supportDigest)
    } else if (!open && dialog.current?.open) dialog.current.close()
  }, [open, value, productionProfileKey, store])
  useEffect(() => {
    if (!open) return
    const refresh = () => { void store.load() }
    window.addEventListener("focus", refresh)
    return () => window.removeEventListener("focus", refresh)
  }, [open, store])
  function update(field: string, next: string) { originalCandidate.current = { ...originalCandidate.current, [field]: next }; setDraft(current => ({ ...current, [field]: next })); setChoices({}) }
  function apply() {
    if ((profileKey && !state.productionProfiles?.some(profile => profile.key === profileKey)) || !evaluation.canApply || state.loading || state.error || state.versionChanged || !state.support?.digest) return
    const conflicts: PreferenceChoices = {}
    for (const conflict of evaluation.conflicts) if (conflict.kind === "conflict" && conflict.resolved) conflicts[conflict.field] = { described: conflict.promptValue!, selected: conflict.value }
    onChange({ ...originalCandidate.current, _review: { supportDigest: state.support.digest, conflicts } }, { productionProfileKey: profileKey || undefined, skillVersionId: profileKey ? state.support.skillVersionId : skillVersionId })
    setOpen(false)
  }
  return <>
    <Button ref={trigger} variant="secondary" className="gap-2" onClick={() => setOpen(true)} aria-haspopup="dialog"><SlidersHorizontal />Preference</Button>
    <dialog ref={dialog} onKeyDown={cycleDialogFocus} aria-labelledby="creative-preference-title" onCancel={event => { event.preventDefault(); setOpen(false) }} onClose={() => { setOpen(false); trigger.current?.focus() }} className="m-auto max-h-[90vh] w-[min(92vw,640px)] overflow-y-auto rounded-2xl border bg-background p-0 text-foreground shadow-xl backdrop:bg-black/40">
      <PreferencePanel productionProfileKey={profileKey} onProfileChange={setProfileKey} supportState={state} evaluation={evaluation} candidates={evaluation.candidates} onUpdate={update} onResolve={conflict => setChoices(current => ({ ...current, [conflict.field]: { described: conflict.promptValue!, selected: conflict.value } }))} onRetry={() => { void store.load() }} onRecheck={() => { setChoices({}); store.acknowledgeVersion() }} onClose={() => setOpen(false)} onApply={apply} onSaveDraft={() => { if (state.accessLost || (profileKey && !state.support?.skillVersionId && !skillVersionId)) return; onChange({ ...originalCandidate.current }, { productionProfileKey: profileKey || undefined, skillVersionId: profileKey ? state.support?.skillVersionId ?? skillVersionId : skillVersionId }); setOpen(false) }} />
    </dialog>
  </>
}
