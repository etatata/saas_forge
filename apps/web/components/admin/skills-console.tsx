"use client"
import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { catalogAPI as api, CatalogPublishBlockedError, canConfigureCatalog, canPublishSkills, describeMissing, emptySkillDraft, localeLabels, publicationLabel, type SkillDetail, type SkillDraft, type SkillFilter, type SkillOptions, type SkillVersion } from "../../../../packages/api-client/src/catalog"
import { recoveryToken } from "../../../../packages/api-client/src/action-recovery"
import { announceSessionChange } from "../../../../packages/api-client/src/session-events"
import { AdminProductionProfiles, ProductionProfileEditor } from "./production-profiles"
import { useAdminSession } from "./admin-boundary"
import { MarketingPlanEditor } from "./marketing-plan-editor"
import { Badge, Empty, errorMessage, Forbidden, formatTime, LoadState, ReasonAction, useConsoleLoad, useStepUp } from "./console-kit"

const publicationRefused = (error: unknown) => error instanceof CatalogPublishBlockedError || (error instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN", "CONFLICT", "INVALID_INPUT", "REAUTHENTICATION_REQUIRED"].includes(error.code))
const unavailablePublicationRecovery = "!unavailable"
function subscribePublicationRecovery(listener: () => void) {
  window.addEventListener("storage", listener); window.addEventListener("focus", listener)
  return () => { window.removeEventListener("storage", listener); window.removeEventListener("focus", listener) }
}
function readPublicationRecovery(key: string) {
  try { const value = window.sessionStorage.getItem(key); return value === null || recoveryToken(value) ? value : unavailablePublicationRecovery }
  catch { return unavailablePublicationRecovery }
}

const skillURL = (id: string) => `/admin/skills/${encodeURIComponent(id)}`
export function SkillsConsole() {
  const { permissions } = useAdminSession(), allowed = permissions.includes("catalog.read")
  const [filter, setFilter] = useState<SkillFilter>({ search: "", publication: "" }), [cursors, setCursors] = useState<(string | null)[]>([null])
  const cursor = cursors.at(-1) ?? null
  const list = useConsoleLoad(allowed ? signal => api.skills(filter, cursor, signal) : null, JSON.stringify([filter, cursor, allowed]))
  if (!allowed) return <Forbidden permission="catalog.read" />
  return <div className="space-y-6"><header className="flex items-center justify-between"><h1 className="text-2xl font-semibold">技能列表</h1>{canConfigureCatalog(permissions) && <Link href="/admin/skills/new" className="text-primary underline">添加技能</Link>}</header>
    <div className="flex gap-3"><Input className="max-w-sm" aria-label="搜索技能" placeholder="搜索名称或标识" value={filter.search} onChange={e => { setFilter({ ...filter, search: e.target.value }); setCursors([null]) }} /><select aria-label="技能发布状态" className="rounded-lg border bg-background p-2" value={filter.publication} onChange={e => { setFilter({ ...filter, publication: e.target.value as SkillFilter["publication"] }); setCursors([null]) }}><option value="">全部发布状态</option><option value="unpublished">未发布</option><option value="published">已发布</option><option value="changed">有未发布修改</option></select></div>
    <LoadState state={list.state} permission="catalog.read" onRetry={list.reload}>{page => <><div className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr>{["技能", "最新版本", "发布状态", "运行状态", "更新时间"].map(label => <th key={label} className="p-3">{label}</th>)}</tr></thead><tbody>{page.items.map(skill => <tr key={skill.id} className="border-t"><td className="p-3"><a className="font-medium text-primary underline" href={skillURL(skill.id)}>{skill.name || skill.code}</a><p className="text-xs text-muted-foreground">{skill.code}</p></td><td className="p-3">v{skill.latestVersion}</td><td className="p-3">{publicationLabel(skill.publication)}</td><td className="p-3">{statusLabel(skill.status)}</td><td className="p-3">{formatTime(skill.updatedAt)}</td></tr>)}</tbody></table>{!page.items.length && <Empty>{filter.search || filter.publication ? "没有匹配的技能，请调整筛选。" : "暂无技能，可添加并保存草稿。"}</Empty>}</div><div className="flex gap-3"><Button variant="outline" disabled={cursors.length === 1} onClick={() => setCursors(cursors.slice(0, -1))}>上一页</Button><Button variant="outline" disabled={!page.pageInfo.nextCursor} onClick={() => setCursors([...cursors, page.pageInfo.nextCursor])}>下一页</Button></div></>}</LoadState></div>
}
const statusLabel = (status: string) => ({ active: "启用", disabled: "普通停用", emergency_stopped: "紧急停止" })[status] ?? status
export function SkillDetailPage({ id }: { id: string }) {
  const { permissions } = useAdminSession(), allowed = permissions.includes("catalog.read")
  const detail = useConsoleLoad(allowed ? signal => api.skill(id, signal) : null, `${id}:${allowed}`)
  if (!allowed) return <Forbidden permission="catalog.read" />
  return <div className="space-y-5"><Link href="/admin/skills" className="text-sm text-primary underline">返回技能列表</Link><LoadState state={detail.state} permission="catalog.read" onRetry={detail.reload}>{data => <SkillDetailView key={`${data.skill.id}:${data.skill.revision}`} detail={data} onChanged={detail.reload} />}</LoadState></div>
}
function SkillDetailView({ detail, onChanged }: { detail: SkillDetail; onChanged: () => void }) {
  const { permissions, userId } = useAdminSession(), stepUp = useStepUp()
  const [version, setVersion] = useState(detail.latest.id), [error, setError] = useState(""), [pending, setPending] = useState(false), [missing, setMissing] = useState<string[]>([])
  const preview = useConsoleLoad(signal => api.preview(detail.skill.id, version, signal), version)
  const deps = useConsoleLoad(signal => api.dependencies(detail.skill.id, signal), detail.skill.id)
  const [unknownLocal, setUnknownVersion] = useState<string | null>(null)
  const recoveryKey = `saasforge-admin-publication-v1:${JSON.stringify([userId, detail.skill.id])}`
  const recoveryRecord = useSyncExternalStore(subscribePublicationRecovery, () => readPublicationRecovery(recoveryKey), () => undefined)
  const [storageFailure, setStorageFailure] = useState(false)
  const recoveryReady = recoveryRecord !== undefined && recoveryRecord !== unavailablePublicationRecovery && !storageFailure
  const unknownVersion = unknownLocal ?? (recoveryRecord && recoveryRecord !== unavailablePublicationRecovery ? recoveryRecord : null)
  function remember(versionId: string) {
    window.sessionStorage.setItem(recoveryKey, versionId)
    if (window.sessionStorage.getItem(recoveryKey) !== versionId) throw new Error("publication recovery unavailable")
  }
  function forget(originalVersion: string) {
    const current = readPublicationRecovery(recoveryKey)
    if (current === null) return
    if (current !== originalVersion) throw new Error("publication context changed")
    window.sessionStorage.removeItem(recoveryKey)
    if (window.sessionStorage.getItem(recoveryKey) !== null) throw new Error("publication recovery unavailable")
  }
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])
  async function reconcilePublication() {
    if (!unknownVersion || pending) return
    setPending(true)
    try {
      const current = await api.skill(detail.skill.id)
      if (!alive.current) return
      if (current.published?.id === unknownVersion || current.publications.some(item => item.toVersionId === unknownVersion)) { forget(unknownVersion); onChanged() }
      else setError("尚未读到原版本的发布记录，结果仍未知。请继续核对原版本，不可再次发布。")
    } catch (reason) { if (alive.current) { setError(errorMessage(reason)); if (reason instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN"].includes(reason.code)) announceSessionChange("admin") } }
    finally { if (alive.current) setPending(false) }
  }
  async function publish() {
    if (pending || unknownVersion || !recoveryReady) return
    setPending(true); setError(""); setMissing([])
    try {
      await stepUp.run(async () => {
        if (!alive.current || readPublicationRecovery(recoveryKey) !== null) throw new DOMException("Publication context changed", "AbortError")
        remember(version)
        try { return await api.publish(detail.skill.id, detail.skill.revision, version) }
        catch (reason) {
          // A definite refusal is resolved before waiting for another verification.
          // The next actual POST records its locator again; unknown results retain it.
          if (publicationRefused(reason)) forget(version)
          throw reason
        }
      })
      if (alive.current) { forget(version); onChanged() }
    }
    catch (e) {
      if (!alive.current) {
        const refused = publicationRefused(e)
        if (refused && readPublicationRecovery(recoveryKey) === version) { try { forget(version) } catch { /* A later mount remains closed if storage cannot be cleared. */ } }
        return
      }
      if (e instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN"].includes(e.code)) { try { forget(version) } catch {} announceSessionChange("admin"); return }
      setError(errorMessage(e))
      if (e instanceof CatalogPublishBlockedError) { try { forget(version) } catch { setStorageFailure(true) } setMissing(e.missing.map(describeMissing)) }
      else if (!(e instanceof AuthError && ["CONFLICT", "INVALID_INPUT", "REAUTHENTICATION_REQUIRED"].includes(e.code))) { setUnknownVersion(version); setError("此版本的发布结果未知，请读取原版本发布状态后再继续。") }
      else { try { forget(version) } catch { setStorageFailure(true) } }
    }
    finally { if (alive.current) setPending(false) }
  }
  const versions = [...new Map([detail.latest, ...(detail.published ? [detail.published] : [])].map(v => [v.id, { id: v.id, version: v.version }])).values()]
  for (const entry of detail.publications) if (!versions.some(v => v.id === entry.toVersionId)) versions.push({ id: entry.toVersionId, version: entry.toVersion })
  return <div className="space-y-6"><header className="flex flex-wrap items-center justify-between gap-4"><div><h1 className="text-2xl font-semibold">{detail.skill.name || detail.skill.code}</h1><p className="text-sm text-muted-foreground">{detail.skill.code} · 修订 {detail.skill.revision} · {statusLabel(detail.skill.status)}</p></div>{canConfigureCatalog(permissions) && recoveryReady && !unknownVersion && !pending && <a href={`${skillURL(detail.skill.id)}/edit`} className="text-primary underline">编辑新版本</a>}</header>
    <label className="flex items-center gap-3 text-sm">查看版本<select aria-label="查看版本" disabled={pending || !!unknownVersion || !recoveryReady} value={version} onChange={e => setVersion(e.target.value)} className="rounded-lg border bg-background p-2">{versions.map(v => <option key={v.id} value={v.id}>v{v.version}{v.id === detail.latest.id ? "（最新）" : ""}</option>)}</select></label>
    <LoadState state={preview.state} permission="catalog.read" onRetry={preview.reload}>{data => <section className="space-y-4 rounded-xl border p-5"><h2 className="font-semibold">版本预览与发布校验</h2><AdminProductionProfiles profiles={data.version.productionProfiles} versionId={data.version.id} published={data.version.state === "published"} /><p className="text-sm">执行规则：{data.version.workflow || "未选择"}；能力：{data.version.capabilities.join("、") || "未选择"}</p>{data.version.marketingPlan && <p className="rounded-lg bg-muted p-3 text-sm">首次总报价上限：{data.version.marketingPlan.aspectRatio} · {data.version.marketingPlan.resolution} · {Number(data.version.marketingPlan.durationMs) / 1000} 秒；镜头 {data.version.marketingPlan.maxShots} 个，关键帧 {data.version.marketingPlan.maxKeyframes} 张；{data.version.marketingPlan.voiceTierId ? `AI 配音最多 ${data.version.marketingPlan.maxVoiceCharacters} 字` : "不含 AI 配音，可使用已上传音轨"}。</p>}{data.locales.map(view => <article key={view.locale} className="space-y-2 rounded-lg bg-muted/40 p-4"><h3 className="font-medium">{localeLabels[view.locale]} · {view.name || "未填写名称"}</h3><p className="text-sm whitespace-pre-wrap">{view.description}</p><ul className="text-sm">{view.inputs.map(input => <li key={input.key}>输入：{input.label || input.key}（{input.kind}，{input.required ? "必填" : "可选"}）</li>)}{view.confirmations.map(item => <li key={item.key}>确认：{item.label || item.key}</li>)}</ul></article>)}<Badge tone={data.readiness.publishable ? "default" : "warning"}>{data.readiness.publishable ? "发布校验通过" : "发布条件未齐全"}</Badge><ul className="list-inside list-disc text-sm">{data.readiness.missing.map((item, i) => <li key={i}>{describeMissing(item)}</li>)}</ul>{canPublishSkills(permissions) && data.version.state === "draft" && <Button disabled={pending || !!unknownVersion || !recoveryReady} onClick={publish}>{pending ? "发布中…" : "确认发布此版本"}</Button>}</section>}</LoadState>
    {(error || unknownVersion || recoveryRecord === unavailablePublicationRecovery || storageFailure) && <div role="alert" className="text-sm text-destructive">{error || (!recoveryReady ? "发布恢复记录不可用，已停止提交。请恢复浏览器存储后刷新并核对原版本。" : "存在待核对的原版本发布，请读取原版本发布状态。")}<ul>{missing.map((message, i) => <li key={i}>{message}</li>)}</ul>{unknownVersion ? <Button variant="outline" disabled={pending} onClick={reconcilePublication}>读取原版本发布状态</Button> : <Button variant="outline" disabled={pending} onClick={onChanged}>重新加载当前版本</Button>}</div>}
    <section className="space-y-3 rounded-xl border p-5"><h2 className="font-semibold">模板依赖与运行状态</h2><LoadState state={deps.state} permission="catalog.read" onRetry={deps.reload}>{items => items.length ? <ul className="text-sm">{items.map(item => <li key={item.id}>{item.code} · v{item.version} · {statusLabel(item.status)}</li>)}</ul> : <Empty>暂无模板依赖。</Empty>}</LoadState>
      {canPublishSkills(permissions) && recoveryReady && !unknownVersion && !pending && <div className="flex flex-wrap gap-3">{([['active', '恢复启用'], ['disabled', '普通停用'], ['emergency_stopped', '紧急停止']] as const).filter(([status]) => status !== detail.skill.status).map(([status, label]) => <ReasonAction key={status} label={label} confirmLabel={`确认${label}`} description={`${label}将写入审计，影响新的技能选择和依赖模板；请先核对上述依赖。历史版本保留。`} destructive={status !== "active"} run={stepUp.run} onSubmit={async reason => { await api.setStatus(detail.skill.id, status, reason); onChanged() }} />)}</div>}</section>
    <section className="space-y-3"><h2 className="font-semibold">发布记录</h2>{detail.publications.length ? <ul className="space-y-2 text-sm">{detail.publications.map(item => <li key={item.id}>v{item.fromVersion ?? "—"} → v{item.toVersion} · {item.publishedByEmail || item.publishedBy} · {formatTime(item.publishedAt)}</li>)}</ul> : <Empty>尚未发布，草稿仅供后台预览。</Empty>}</section>{stepUp.dialog}</div>
}

export function SkillEditPage({ id }: { id?: string }) {
  const { permissions } = useAdminSession(), allowed = canConfigureCatalog(permissions)
  const data = useConsoleLoad(allowed ? async signal => ({ options: await api.options(signal), detail: id ? await api.skill(id, signal) : null }) : null, `${id}:${allowed}`)
  if (!allowed) return <Forbidden permission={permissions.includes("catalog.read") ? "catalog.configure" : "catalog.read"} />
  return <div className="max-w-4xl space-y-5"><a href={id ? skillURL(id) : "/admin/skills"} className="text-sm text-primary underline">返回{ id ? "详情" : "列表" }</a><LoadState state={data.state} permission="catalog.configure" onRetry={data.reload}>{value => <SkillEditor options={value.options} initial={value.detail} />}</LoadState></div>
}
function toDraft(version: SkillVersion): SkillDraft { return { display: version.display, workflow: version.workflow as SkillDraft["workflow"], capabilities: version.capabilities, inputs: version.inputs, confirmations: version.confirmations, marketingPlan: version.marketingPlan ?? null, ...(version.productionProfiles ? { productionProfiles: structuredClone(version.productionProfiles) } : {}) } }
function SkillEditor({ options, initial }: { options: SkillOptions; initial: SkillDetail | null }) {
  const router = useRouter()
  const [draft, setDraft] = useState<SkillDraft>(() => initial ? toDraft(initial.latest) : emptySkillDraft(options.enabledLocales)), [code, setCode] = useState(initial?.skill.code ?? "")
  const [dirty, setDirty] = useState(false), [pending, setPending] = useState(false), [error, setError] = useState(""), [conflict, setConflict] = useState(false), [revision, setRevision] = useState(initial?.skill.revision ?? "")
  useEffect(() => {
    if (!dirty) return
    const beforeUnload = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = "" }
    const navigation = (e: MouseEvent) => { const target = e.target instanceof Element ? e.target.closest("a[href]") : null; if (target && !window.confirm("有未保存的技能修改，确认离开？")) { e.preventDefault(); e.stopPropagation() } }
    window.addEventListener("beforeunload", beforeUnload); document.addEventListener("click", navigation, true)
    return () => { window.removeEventListener("beforeunload", beforeUnload); document.removeEventListener("click", navigation, true) }
  }, [dirty])
  function change(next: SkillDraft) { setDraft(next); setDirty(true) }
  async function save(e: FormEvent) {
    e.preventDefault(); if (pending) return
    setPending(true); setError("")
    try { const result = initial ? await api.saveDraft(initial.skill.id, revision, draft) : await api.create(code, draft); setDirty(false); router.push(skillURL(result.skill.id)) }
    catch (e) { setError(errorMessage(e)); setConflict(e instanceof AuthError && e.code === "CONFLICT"); setPending(false) }
  }
  async function rebase() {
    if (!initial || pending) return
    setPending(true)
    try { const current = await api.skill(initial.skill.id); setRevision(current.skill.revision); setConflict(false); setError("已读取最新修订号，本地输入保留。请核对最新详情，再保存为新版本。") } catch (e) { setError(errorMessage(e)) } finally { setPending(false) }
  }
  const locales = options.supportedLocales
  return <form onSubmit={save} className="space-y-6"><h1 className="text-2xl font-semibold">{initial ? "编辑技能新版本" : "添加技能"}</h1><fieldset disabled={pending} className="space-y-5 rounded-xl border p-5"><legend className="px-2 font-semibold">展示信息</legend><label className="grid gap-2 text-sm">技能标识<Input required maxLength={80} disabled={!!initial} value={code} onChange={e => { setCode(e.target.value); setDirty(true) }} /></label>{locales.map(locale => <div key={locale} className="space-y-3"><h2 className="text-sm font-medium">{localeLabels[locale]}{options.enabledLocales.includes(locale) ? "（已启用）" : "（未启用，仅预填）"}</h2><label className="grid gap-2 text-sm">名称<Input maxLength={200} value={draft.display[locale]?.name ?? ""} onChange={e => change({ ...draft, display: { ...draft.display, [locale]: { name: e.target.value, description: draft.display[locale]?.description ?? "" } } })} /></label><label className="grid gap-2 text-sm">简介<textarea className="min-h-24 rounded-lg border bg-background p-3" maxLength={4000} value={draft.display[locale]?.description ?? ""} onChange={e => change({ ...draft, display: { ...draft.display, [locale]: { name: draft.display[locale]?.name ?? "", description: e.target.value } } })} /></label></div>)}</fieldset>
    <fieldset disabled={pending} className="space-y-4 rounded-xl border p-5"><legend className="px-2 font-semibold">输入要求与确认节点</legend>{draft.inputs.map((input, i) => <div key={i} className="space-y-2 rounded-lg border p-3"><label className="grid gap-1 text-sm">输入键<Input aria-label={`输入键 ${i + 1}`} value={input.key} onChange={e => change({ ...draft, inputs: draft.inputs.map((v, n) => n === i ? { ...v, key: e.target.value } : v) })} /></label><select aria-label={`输入类型 ${i + 1}`} value={input.kind} className="rounded border bg-background p-2" onChange={e => change({ ...draft, inputs: draft.inputs.map((v, n) => n === i ? { ...v, kind: e.target.value as typeof input.kind } : v) })}>{["text", "image", "video", "audio"].map(kind => <option key={kind}>{kind}</option>)}</select><label className="ml-3 text-sm"><input type="checkbox" checked={input.required} onChange={e => change({ ...draft, inputs: draft.inputs.map((v, n) => n === i ? { ...v, required: e.target.checked } : v) })} /> 必填</label>{locales.map(locale => <label key={locale} className="grid gap-1 text-sm">{localeLabels[locale]}输入文案<Input value={input.labels[locale] ?? ""} onChange={e => change({ ...draft, inputs: draft.inputs.map((v, n) => n === i ? { ...v, labels: { ...v.labels, [locale]: e.target.value } } : v) })} /></label>)}<Button type="button" variant="ghost" onClick={() => change({ ...draft, inputs: draft.inputs.filter((_, n) => n !== i) })}>删除输入</Button></div>)}<Button type="button" variant="outline" onClick={() => change({ ...draft, inputs: [...draft.inputs, { key: "", kind: "text", required: true, labels: {} }] })}>添加输入要求</Button>
    {draft.confirmations.map((item, i) => <div key={i} className="space-y-2 rounded-lg border p-3"><label className="grid gap-1 text-sm">确认节点键<Input value={item.key} onChange={e => change({ ...draft, confirmations: draft.confirmations.map((v, n) => n === i ? { ...v, key: e.target.value } : v) })} /></label>{locales.map(locale => <label key={locale} className="grid gap-1 text-sm">{localeLabels[locale]}确认文案<Input value={item.labels[locale] ?? ""} onChange={e => change({ ...draft, confirmations: draft.confirmations.map((v, n) => n === i ? { ...v, labels: { ...v.labels, [locale]: e.target.value } } : v) })} /></label>)}<Button type="button" variant="ghost" onClick={() => change({ ...draft, confirmations: draft.confirmations.filter((_, n) => n !== i) })}>删除确认节点</Button></div>)}<Button type="button" variant="outline" onClick={() => change({ ...draft, confirmations: [...draft.confirmations, { key: "", labels: {} }] })}>添加确认节点</Button></fieldset>
    <fieldset disabled={pending} className="space-y-3 rounded-xl border p-5"><legend className="px-2 font-semibold">执行规则与能力</legend><label className="grid gap-2 text-sm">执行规则<select className="rounded-lg border bg-background p-2" value={draft.workflow ?? ""} onChange={e => change({ ...draft, workflow: e.target.value as SkillDraft["workflow"] || null, marketingPlan: e.target.value === "marketing_video" ? draft.marketingPlan : null })}><option value="">未选择</option>{options.workflows.map(workflow => <option key={workflow.key} value={workflow.key}>{workflow.label}</option>)}</select></label><p className="text-xs text-muted-foreground">只能选用已注册的工作流。未发布能力可保存草稿，发布时由服务端校验路由和价格。</p>{options.capabilities.map(capability => <label key={capability.code} className="flex items-center gap-2 text-sm"><input type="checkbox" checked={draft.capabilities.includes(capability.code)} onChange={e => change({ ...draft, capabilities: e.target.checked ? [...draft.capabilities, capability.code] : draft.capabilities.filter(code => code !== capability.code) })} />{capability.name || capability.code} · {capability.published ? "已发布" : "未发布"}</label>)}{!options.capabilities.length && <Empty>暂无能力，请先在 AI 配置中维护。</Empty>}</fieldset>
    <ProductionProfileEditor profiles={draft.productionProfiles} presets={options.productionProfilePresets} disabled={pending} onChange={productionProfiles => change({ ...draft, productionProfiles })} />
    {draft.workflow === "marketing_video" && <MarketingPlanEditor value={draft.marketingPlan} capabilities={draft.capabilities} disabled={pending} onChange={marketingPlan => change({ ...draft, marketingPlan })} />}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}{conflict && <div className="space-y-2 rounded-lg border p-4"><p className="text-sm">其他人已更新此技能。本地输入已保留，请核对最新版本后显式继续。</p><a href={initial ? skillURL(initial.skill.id) : "#"} target="_blank" rel="noreferrer" className="mr-3 text-primary underline">新标签查看最新详情</a><Button type="button" variant="outline" onClick={rebase} disabled={pending}>保留输入并读取最新修订</Button></div>}<Button type="submit" disabled={pending || conflict}>{pending ? "保存中…" : "保存草稿"}</Button></form>
}
