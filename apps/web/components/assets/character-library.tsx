"use client"

import { MerchantSidebar } from "@/components/merchant-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore } from "react"
import { AudioLines, Info, LoaderCircle, Pencil, Plus, Search, UserRound } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { CharactersStore, type CharacterDraft, type LicenseDraft } from "../../../../packages/api-client/src/characters-store"
import { readCharacterFile, type AssetLicense, type Character } from "../../../../packages/api-client/src/characters"
import { listMaterialAssets, readMaterialPreview, type MaterialUpload } from "../../../../packages/api-client/src/materials"
import { AuthError } from "../../../../packages/api-client/src/auth"

const stateLabel: Record<AssetLicense["state"], string> = { valid: "有效", not_started: "未生效", expired: "已过期", revoked: "已撤销", incomplete: "信息不全" }
const stateTone: Record<AssetLicense["state"], string> = { valid: "bg-emerald-100 text-emerald-800", not_started: "bg-amber-100 text-amber-800", expired: "bg-muted text-muted-foreground", revoked: "bg-destructive/10 text-destructive", incomplete: "bg-amber-100 text-amber-800" }
const subjectLabel = { character: "形象", voice: "声音", file: "文件" } as const
const day = (value: string) => {
  const d = new Date(value)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`
}
const localInput = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)

function useBlob(load: (signal: AbortSignal) => Promise<Blob>, deps: unknown[]) {
  const [url, setUrl] = useState("")
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    let active = true, objectUrl = ""
    void load(request.signal).then(blob => { if (active) { objectUrl = URL.createObjectURL(blob); setUrl(objectUrl) } }).catch(() => { if (active) setFailed(true) })
    return () => { active = false; request.abort(); if (objectUrl) URL.revokeObjectURL(objectUrl) }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)
  return { url, failed }
}

function CharacterFile({ workspaceId, character, fileVersionId, kind, className }: { workspaceId: string; character: Character; fileVersionId: string; kind: "image" | "audio"; className?: string }) {
  const { url, failed } = useBlob(signal => readCharacterFile(workspaceId, character.id, fileVersionId, signal), [workspaceId, character.id, fileVersionId])
  if (failed) return <p role="alert" className="text-sm text-destructive">预览加载失败</p>
  if (!url) return <div role="status" className={`grid place-items-center bg-muted ${className ?? ""}`}><LoaderCircle className="size-5 animate-spin" /><span className="sr-only">正在加载</span></div>
  if (kind === "audio") return <audio aria-label={`${character.name} 标准声音`} src={url} controls preload="metadata" className="w-full" />
  // 私有鉴权代理不交给共享图片优化缓存。
  return <img src={url} alt={`${character.name} 参考形象`} className={`object-cover ${className ?? ""}`} />
}

function MaterialOption({ workspaceId, item }: { workspaceId: string; item: MaterialUpload }) {
  const { url } = useBlob(signal => readMaterialPreview(workspaceId, item, signal), [workspaceId, item.id, item.versionId])
  if (item.media?.kind === "audio") return url ? <audio aria-label={`${item.name} 试听`} src={url} controls preload="metadata" className="w-full" /> : <AudioLines className="size-6 text-muted-foreground" />
  return url ? <img src={url} alt={item.name} className="h-24 w-full object-cover" /> : <div className="h-24 w-full bg-muted" />
}

function MediaPicker({ workspaceId, kind, value, onChange, disabled }: { workspaceId: string; kind: "image" | "audio"; value: string | null; onChange: (id: string | null) => void; disabled: boolean }) {
  const [items, setItems] = useState<MaterialUpload[]>([])
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState("")
  const request = useRef<AbortController | null>(null)
  const fetchPage = async (after: string) => {
    request.current?.abort()
    request.current = new AbortController()
    const signal = request.current.signal
    try {
      const page = await listMaterialAssets(workspaceId, { kind, state: "ready", cursor: after }, signal)
      if (signal.aborted) return
      setItems(old => after ? [...old, ...page.items] : page.items); setCursor(page.nextCursor); setError("")
    } catch (e) { if (!signal.aborted) setError(e instanceof AuthError ? e.message : "素材加载失败，请重试。") }
  }
  useEffect(() => { void fetchPage(""); return () => request.current?.abort() // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspaceId, kind])
  return <fieldset className="space-y-2" disabled={disabled}>
    <legend className="text-sm font-medium">{kind === "image" ? "参考形象（当前空间已就绪图片）" : "标准声音（可选，当前空间已就绪音频）"}</legend>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {kind === "audio" && <label className="flex items-center gap-2 text-sm"><input type="radio" name="voice" checked={value === null} onChange={() => onChange(null)} />不设置声音</label>}
    {items.length === 0 && !error && <p className="text-sm text-muted-foreground">没有可选的已就绪{kind === "image" ? "图片" : "音频"}，请先到素材页上传。</p>}
    <div className="grid gap-3 sm:grid-cols-3">
      {items.map(item => <label key={item.versionId} className={`grid gap-2 rounded-lg border p-2 text-xs ${value === item.versionId ? "ring-2 ring-primary" : ""}`}>
        <MaterialOption workspaceId={workspaceId} item={item} />
        <span className="flex items-center gap-2"><input type="radio" name={kind} checked={value === item.versionId} onChange={() => onChange(item.versionId)} /><span className="break-all">{item.name}</span></span>
      </label>)}
    </div>
    {cursor && <Button type="button" variant="outline" size="sm" onClick={() => void fetchPage(cursor)}>加载更多</Button>}
  </fieldset>
}

function LicenseCard({ character, data, onRevoke, busy }: { character: Character; data: AssetLicense; onRevoke: () => void; busy: boolean }) {
  return <div className="grid gap-2 rounded-lg border p-3 text-sm">
    <div className="flex items-center justify-between gap-2"><span className="font-medium">{subjectLabel[data.subjectType]}许可</span><span className={`rounded-full px-2 py-0.5 text-xs ${stateTone[data.state]}`}>{stateLabel[data.state]}</span></div>
    <dl className="grid grid-cols-[4rem_1fr] gap-y-1 text-muted-foreground">
      <dt>用途</dt><dd className="text-foreground">{data.purpose === "marketing" ? "门店营销" : data.purpose}</dd>
      <dt>范围</dt><dd className="text-foreground">{data.scope === "workspace" ? "本空间" : "未登记"}</dd>
      <dt>地域</dt><dd className="text-foreground">{data.region}</dd>
      <dt>有效期</dt><dd className="text-foreground">{day(data.startsAt)} 至 {day(data.expiresAt)}</dd>
      <dt>依据</dt><dd className="text-foreground">{data.rightsBasis === "self_owned" ? "自有" : data.rightsBasis === "synthetic" ? "合成" : "未登记"} · {data.evidenceRef}</dd>
    </dl>
    {(data.state === "valid" || data.state === "not_started") && <Button variant="outline" size="sm" disabled={busy} onClick={() => { if (window.confirm(`撤销「${character.name}」的${subjectLabel[data.subjectType]}许可？撤销后使用该角色的新提交和重试将被阻止，且不能恢复。`)) onRevoke() }}>撤销许可</Button>}
  </div>
}

export function CharacterLibrary({ workspaceId }: { workspaceId: string }) {
  const [store] = useState(() => new CharactersStore(workspaceId))
  const data = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const [query, setQuery] = useState("")
  const [form, setForm] = useState<CharacterDraft | null>(null)
  const [licenseForm, setLicenseForm] = useState<LicenseDraft | null>(null)
  useEffect(() => { void store.load(query) }, [store, query])
  useEffect(() => () => store.dispose(), [store])
  const character = data.character
  const dirty = !!form || !!licenseForm
  const safeToLeave = () => !dirty || window.confirm("当前填写尚未保存，确定放弃吗？")
  const startEdit = (target: Character | null) => {
    if (!safeToLeave()) return
    setLicenseForm(null)
    if (!target) store.startNew()
    setForm(target ? { name: target.name, imageFileVersionId: target.currentVersion.imageFileVersionId, voiceFileVersionId: target.currentVersion.voiceFileVersionId ?? null } : { name: "", imageFileVersionId: "", voiceFileVersionId: null })
  }
  const startLicense = () => {
    const now = new Date()
    setLicenseForm({ subjectType: "character", rightsBasis: "self_owned", region: "CN", startsAt: localInput(now), expiresAt: localInput(new Date(now.getTime() + 365 * 864e5)), evidenceRef: "" })
  }
  if (data.denied) return <main className="p-8"><p role="alert">{data.error || "身份或空间权限已变化，请重新加载页面。"}</p><a href="/spaces" className="mt-4 inline-block underline">返回空间列表</a></main>
  const tabs = [["materials", "素材"], ["products", "商品"], ["stores", "门店"], ["brands", "品牌"], ["characters", "角色"], ["system", "系统资料"]]
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <MerchantSidebar workspaceId={workspaceId} section="assets" assetPage="characters" beforeNavigate={safeToLeave} />
    <main className="min-w-0 space-y-6 p-6 lg:p-10">
      <header><h1 className="text-3xl font-semibold">资产</h1><p className="mt-2 text-sm text-muted-foreground">维护角色的参考形象、标准声音和使用许可；角色只能在有效许可范围内使用。</p></header>
      <nav aria-label="资产分类" className="flex gap-6 border-b pb-3">{tabs.map(([path, label]) => <a key={path} href={`/w/${workspaceId}/assets/${path}`} aria-current={path === "characters" ? "page" : undefined} onClick={e => { if (!safeToLeave()) e.preventDefault() }} className={path === "characters" ? "font-semibold text-primary" : "text-muted-foreground"}>{label}</a>)}</nav>
      <div className="flex flex-wrap items-center gap-3">
        <label className="relative max-w-lg flex-1"><span className="sr-only">搜索角色</span><Search className="absolute left-3 top-2.5 size-4 text-muted-foreground" /><Input value={query} onValueChange={setQuery} placeholder="搜索角色" className="pl-9" /></label>
        <Button variant="outline" disabled={data.pending} onClick={() => void store.load(query)}>刷新列表</Button>
        <Button className="ml-auto" disabled={data.pending} onClick={() => startEdit(null)}><Plus />新增角色</Button>
      </div>
      {data.error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{data.error}</p>}
      {data.notice && <p role="status" className="rounded-lg bg-amber-50 p-3 text-sm">{data.notice}</p>}
      <div className="grid gap-6 lg:grid-cols-[260px_1fr]">
        <section aria-label="角色列表" aria-busy={data.pending} className="space-y-2 rounded-2xl border p-3">
          {data.items.length === 0 && !data.pending && <p className="p-4 text-sm text-muted-foreground">{query ? "没有匹配的角色" : "还没有角色。新增角色时选择已就绪的参考图片，再登记使用许可。"}</p>}
          {data.items.map(item => <button key={item.id} type="button" aria-current={character?.id === item.id ? "true" : undefined} disabled={data.pending} onClick={() => { if (safeToLeave()) { setForm(null); setLicenseForm(null); void store.select(item.id) } }} className={`flex w-full items-center gap-3 rounded-xl p-2 text-left ${character?.id === item.id ? "bg-primary/10" : "hover:bg-muted"}`}>
            <CharacterFile key={item.currentVersion.imageFileVersionId} workspaceId={workspaceId} character={item} fileVersionId={item.currentVersion.imageFileVersionId} kind="image" className="size-10 rounded-lg" />
            <span className="min-w-0 flex-1"><span className="block truncate font-medium">{item.name}</span><span className="text-xs text-muted-foreground">{item.licenses.some(l => l.subjectType === "character" && l.state === "valid") ? "形象许可有效" : "无有效形象许可"}</span></span>
          </button>)}
          {data.nextCursor && <Button variant="outline" size="sm" disabled={data.pending} onClick={() => void store.loadMore()}>加载更多</Button>}
        </section>
        <section aria-label="角色详情" className="space-y-4 rounded-2xl border p-5">
          {form ? <form className="space-y-4" onSubmit={async e => { e.preventDefault(); if (await store.save(form)) setForm(null) }}>
            <h2 className="text-xl font-semibold">{character ? `编辑角色 · 当前版本 ${character.revision}` : "新增角色"}</h2>
            <label className="block text-sm font-medium">名称 *<Input value={form.name} maxLength={100} onValueChange={name => setForm({ ...form, name })} className="mt-1" /></label>
            <MediaPicker workspaceId={workspaceId} kind="image" value={form.imageFileVersionId || null} disabled={data.pending} onChange={id => setForm({ ...form, imageFileVersionId: id ?? "" })} />
            <MediaPicker workspaceId={workspaceId} kind="audio" value={form.voiceFileVersionId} disabled={data.pending} onChange={id => setForm({ ...form, voiceFileVersionId: id })} />
            {character && <p className="text-xs text-muted-foreground">保存会生成新版本，已采用旧版本的记录不变。许可按角色登记；更换形象或声音后，请核对现有许可是否仍然覆盖。</p>}
            <div className="flex gap-3"><Button type="submit" disabled={data.pending || !form.name.trim() || !form.imageFileVersionId}>{character ? "保存新版本" : "创建角色"}</Button><Button type="button" variant="outline" disabled={data.pending} onClick={() => setForm(null)}>取消</Button></div>
          </form> : !character ? <div className="grid place-items-center gap-2 p-10 text-center text-muted-foreground"><UserRound className="size-10" /><p>选择一个角色查看形象、声音和许可</p></div> : <>
            <div className="flex items-center justify-between gap-3"><h2 className="text-2xl font-semibold">{character.name}</h2><Button variant="outline" disabled={data.pending} onClick={() => startEdit(character)}><Pencil />编辑角色</Button></div>
            <div className="grid gap-4 xl:grid-cols-2">
              <div className="space-y-2 rounded-xl border p-3"><h3 className="font-medium">参考形象</h3><CharacterFile key={character.currentVersion.imageFileVersionId} workspaceId={workspaceId} character={character} fileVersionId={character.currentVersion.imageFileVersionId} kind="image" className="aspect-[4/5] w-full rounded-lg" /><p className="text-xs text-muted-foreground">版本 {character.currentVersion.revision}</p></div>
              <div className="space-y-4">
                <div className="space-y-2 rounded-xl border p-3"><h3 className="font-medium">标准声音</h3>{character.currentVersion.voiceFileVersionId ? <CharacterFile key={character.currentVersion.voiceFileVersionId} workspaceId={workspaceId} character={character} fileVersionId={character.currentVersion.voiceFileVersionId} kind="audio" /> : <p className="text-sm text-muted-foreground">未设置声音</p>}</div>
                <div className="space-y-3 rounded-xl border p-3">
                  <div className="flex items-center justify-between"><h3 className="font-medium">使用许可</h3>{!licenseForm && <Button size="sm" variant="outline" disabled={data.pending} onClick={startLicense}><Plus />登记许可</Button>}</div>
                  {character.licenses.length === 0 && <p className="text-sm text-muted-foreground">尚未登记许可，不能用于项目。</p>}
                  {character.licenses.map(l => <LicenseCard key={l.id} character={character} data={l} busy={data.pending} onRevoke={() => void store.revoke(l.id)} />)}
                  {licenseForm && <form className="grid gap-3 rounded-lg bg-muted/40 p-3 text-sm" onSubmit={async e => { e.preventDefault(); if (await store.license(licenseForm)) setLicenseForm(null) }}>
                    <label>适用<select value={licenseForm.subjectType} onChange={e => setLicenseForm({ ...licenseForm, subjectType: e.target.value as LicenseDraft["subjectType"] })} className="ml-2 rounded border bg-background p-1"><option value="character">形象</option>{character.currentVersion.voiceFileVersionId && <option value="voice">声音</option>}</select></label>
                    <label>权利依据<select value={licenseForm.rightsBasis} onChange={e => setLicenseForm({ ...licenseForm, rightsBasis: e.target.value as LicenseDraft["rightsBasis"] })} className="ml-2 rounded border bg-background p-1"><option value="self_owned">自有</option><option value="synthetic">合成</option></select></label>
                    <p className="text-muted-foreground">用途：门店营销 · 范围：本空间</p>
                    <label>地域<Input value={licenseForm.region} maxLength={2} onValueChange={region => setLicenseForm({ ...licenseForm, region: region.toUpperCase() })} className="mt-1 w-24" /></label>
                    <label>生效时间<input type="datetime-local" value={licenseForm.startsAt} onChange={e => setLicenseForm({ ...licenseForm, startsAt: e.target.value })} className="mt-1 block rounded border bg-background p-1" /></label>
                    <label>到期时间<input type="datetime-local" value={licenseForm.expiresAt} onChange={e => setLicenseForm({ ...licenseForm, expiresAt: e.target.value })} className="mt-1 block rounded border bg-background p-1" /></label>
                    <label>证据引用<Input value={licenseForm.evidenceRef} maxLength={255} placeholder="例如合同编号或授权书存档号" onValueChange={evidenceRef => setLicenseForm({ ...licenseForm, evidenceRef })} className="mt-1" /></label>
                    <p className="text-xs text-muted-foreground">许可登记后不能修改，只能撤销后重新登记。</p>
                    <div className="flex gap-2"><Button type="submit" size="sm" disabled={data.pending || !licenseForm.evidenceRef.trim()}>登记</Button><Button type="button" size="sm" variant="outline" onClick={() => setLicenseForm(null)}>取消</Button></div>
                  </form>}
                  <p className="flex items-center gap-1 text-xs text-muted-foreground"><Info className="size-3.5" />仅可在许可范围内使用；提交和重试时按当时的许可状态重新检查。</p>
                </div>
              </div>
            </div>
          </>}
        </section>
      </div>
    </main>
  </div>
}
