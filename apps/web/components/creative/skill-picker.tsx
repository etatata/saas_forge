"use client"

import { cycleDialogFocus } from "@/components/ui/dialog-focus"
import { useEffect, useMemo, useRef, useState } from "react"
import { Check, ChevronLeft, Heart, LoaderCircle, Search, Sparkles, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { creativeSkillsAPI, type CreativeSkill } from "../../../../packages/api-client/src/creative-skills"

type SkillFilter = "all" | "available" | "favorites"

type SkillPickerProps = {
  workspaceId: string
  selectedVersionId: string | null
  selectedName?: string
  onSelect: (versionId: string) => void
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : "技能列表暂时不可用，请稍后重试。"
}

export function SkillPicker({ workspaceId, selectedVersionId, selectedName, onSelect }: SkillPickerProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [filter, setFilter] = useState<SkillFilter>("all")
  const [skills, setSkills] = useState<CreativeSkill[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState("")
  const [detail, setDetail] = useState<CreativeSkill | null>(null)
  const [favoritePending, setFavoritePending] = useState<string | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const detailTrigger = useRef<HTMLButtonElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      setError("")
      void creativeSkillsAPI.search(workspaceId, query, controller.signal)
        .then(setSkills)
        .catch((cause: unknown) => { if (!controller.signal.aborted) setError(errorMessage(cause)) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    }, 180)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [open, query, workspaceId])

  useEffect(() => {
    if (detail && !dialog.current?.open) dialog.current?.showModal()
    if (!detail && dialog.current?.open) dialog.current.close()
  }, [detail])

  const visible = useMemo(() => skills.filter(skill =>
    filter === "available" ? skill.available : filter === "favorites" ? skill.favorite : true,
  ), [filter, skills])

  function closeDetail() {
    setDetail(null)
  }

  function choose(skill: CreativeSkill) {
    if (!skill.available) return
    onSelect(skill.versionId)
    closeDetail()
    setOpen(false)
  }

  async function favorite(skill: CreativeSkill) {
    if (skill.favorite || favoritePending) return
    setFavoritePending(skill.id)
    try {
      await creativeSkillsAPI.favorite(workspaceId, skill.id)
      setSkills(current => current.map(item => item.id === skill.id ? { ...item, favorite: true } : item))
      setDetail(current => current?.id === skill.id ? { ...current, favorite: true } : current)
    } catch (cause) {
      setError(errorMessage(cause))
    } finally {
      setFavoritePending(null)
    }
  }

  return <>
    <Button ref={trigger} variant="secondary" className="gap-2" onClick={() => setOpen(true)} aria-haspopup="dialog">
      <Sparkles />技能：{skills.find(skill => skill.versionId === selectedVersionId)?.name ?? selectedName ?? "营销视频"}
    </Button>
    {open && <section aria-label="技能选择器" className="mt-4 rounded-2xl border bg-card p-4 shadow-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div><h2 className="font-semibold">选择 Skill</h2><p className="text-xs text-muted-foreground">可浏览详情和收藏；只有已开放技能可以立即使用。</p></div>
        <Button variant="ghost" size="icon" aria-label="关闭技能选择器" onClick={() => setOpen(false)}><X /></Button>
      </div>
      <div className="mt-4 flex flex-wrap gap-2">
        <label className="relative min-w-56 flex-1"><Search className="pointer-events-none absolute left-3 top-2.5 size-4 text-muted-foreground" /><Input aria-label="搜索技能" value={query} onValueChange={setQuery} placeholder="搜索名称或描述" className="pl-9" /></label>
        {([['all', '全部'], ['available', '可使用'], ['favorites', '已收藏']] as const).map(([value, label]) => <Button key={value} type="button" size="sm" variant={filter === value ? "default" : "outline"} onClick={() => setFilter(value)}>{label}</Button>)}
      </div>
      {error && <p role="alert" className="mt-3 text-sm text-destructive">{error}</p>}
      {loading ? <p className="mt-5 flex items-center gap-2 text-sm text-muted-foreground"><LoaderCircle className="size-4 animate-spin" />正在读取技能…</p> : visible.length === 0 ? <p className="mt-5 rounded-lg bg-muted/50 p-4 text-sm text-muted-foreground">没有匹配的技能，可调整搜索或筛选。</p> : <ul className="mt-4 grid gap-3 sm:grid-cols-2">{visible.map(skill => <li key={skill.id} className="rounded-xl border p-4">
        <div className="flex items-start justify-between gap-3"><div><h3 className="font-medium">{skill.name || skill.code}</h3><p className="text-xs text-muted-foreground">{skill.code} · v{skill.version}</p></div><span className={skill.available ? "rounded-full bg-primary/15 px-2 py-1 text-xs text-primary" : "rounded-full bg-muted px-2 py-1 text-xs text-muted-foreground"}>{skill.available ? "可使用" : "即将开放"}</span></div>
        <p className="mt-2 line-clamp-2 text-sm text-muted-foreground">{skill.description || "暂无技能说明。"}</p>
        <div className="mt-4 flex flex-wrap gap-2"><Button type="button" size="sm" variant="outline" onClick={event => { detailTrigger.current = event.currentTarget; setDetail(skill) }}>查看详情</Button><Button type="button" size="sm" variant="ghost" disabled={skill.favorite || favoritePending === skill.id} onClick={() => void favorite(skill)} aria-label={skill.favorite ? `${skill.name}已收藏` : `收藏${skill.name}`}><Heart className={skill.favorite ? "fill-current" : ""} />{skill.favorite ? "已收藏" : favoritePending === skill.id ? "收藏中…" : "收藏"}</Button></div>
      </li>)}</ul>}
    </section>}
    <dialog ref={dialog} onKeyDown={cycleDialogFocus} aria-labelledby="creative-skill-detail-title" onCancel={event => { event.preventDefault(); closeDetail() }} onClose={() => { setDetail(null); (detailTrigger.current ?? trigger.current)?.focus() }} className="m-auto w-[min(92vw,560px)] rounded-2xl border bg-background p-0 text-foreground shadow-xl backdrop:bg-black/40">
      {detail && <article className="space-y-5 p-6"><header className="flex items-start justify-between gap-4"><div><p className="text-xs text-muted-foreground">{detail.code} · v{detail.version}</p><h2 id="creative-skill-detail-title" className="mt-1 text-xl font-semibold">{detail.name || detail.code}</h2></div><Button type="button" variant="ghost" size="icon" aria-label="关闭技能详情" onClick={closeDetail}><X /></Button></header><p className="text-sm leading-6">{detail.description || "暂无技能说明。"}</p><p className="rounded-lg bg-muted/50 p-3 text-sm text-muted-foreground">{detail.available ? "该技能已开放。立即使用只会把它选入当前草稿，不会提交、创建任务或扣费。" : "该技能尚未开放，可浏览和收藏；立即使用与提交均不可用。"}</p><div className="flex flex-wrap justify-end gap-3"><Button type="button" variant="outline" onClick={closeDetail}><ChevronLeft />返回列表</Button><Button type="button" variant="ghost" disabled={detail.favorite || favoritePending === detail.id} onClick={() => void favorite(detail)}><Heart className={detail.favorite ? "fill-current" : ""} />{detail.favorite ? "已收藏" : "收藏"}</Button><Button type="button" disabled={!detail.available} onClick={() => choose(detail)}>{detail.available && <Check />}{detail.available ? "立即使用" : "即将开放"}</Button></div></article>}
    </dialog>
  </>
}
