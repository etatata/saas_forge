"use client"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { SkillDraft } from "../../../../packages/api-client/src/catalog"

type Profile = NonNullable<SkillDraft["productionProfiles"]>[number]
const fields = [["visual", "画面"], ["motion", "运动"], ["captions", "字幕"], ["audio", "声音"], ["rhythm", "节奏"], ["quality", "质量检查"]] as const

export function AdminProductionProfiles({ profiles, versionId, published }: { profiles?: readonly Profile[]; versionId: string; published: boolean }) {
  return <section aria-label="制作规范预览" className="space-y-2 rounded-lg border p-4"><h3 className="font-medium">制作规范</h3>{profiles?.length ? profiles.map(profile => <div key={profile.key} className="space-y-2 text-sm"><p>{profile.name} · {profile.key}</p><dl className="grid gap-2 sm:grid-cols-2">{fields.map(([field, label]) => <div key={field}><dt className="text-muted-foreground">{label}</dt><dd>{profile[field]}</dd></div>)}</dl></div>) : <p className="text-sm text-muted-foreground">此版本未附带制作规范，沿用原制作路径。</p>}<p className="text-xs text-muted-foreground">来源：{published ? "已发布" : "草稿"}技能版本 {versionId}。规范声明需通过发布和执行校验后使用。</p></section>
}

export function ProductionProfileEditor({ profiles, presets, disabled, onChange }: { profiles?: readonly Profile[]; presets?: readonly Profile[]; disabled: boolean; onChange: (profiles: Profile[] | undefined) => void }) {
  return <fieldset disabled={disabled} className="space-y-3 rounded-xl border p-5"><legend className="px-2 font-semibold">制作规范</legend><p className="text-sm text-muted-foreground">从服务端已注册候选显式加入草稿，随技能版本发布。当前商品静物规范沿用既有制作能力。</p>{profiles?.map((profile, index) => <div key={profile.key} className="space-y-3 rounded-lg border p-4"><label className="grid gap-2 text-sm">规范名称<Input aria-label="规范名称" value={profile.name} required maxLength={60} onChange={event => onChange(profiles.map((item, i) => i === index ? { ...item, name: event.target.value } : item))} /></label><p className="text-xs text-muted-foreground">规范键：{profile.key}</p><dl className="grid gap-2 text-sm sm:grid-cols-2">{fields.map(([field, label]) => <div key={field}><dt className="text-muted-foreground">{label}</dt><dd>{profile[field]}</dd></div>)}</dl><Button type="button" variant="outline" onClick={() => onChange(undefined)}>移除此版本的规范声明</Button></div>)}{!profiles?.length && <><p className="text-sm text-muted-foreground">尚未加入规范，旧技能保留原路径。</p>{presets?.map(profile => <Button key={profile.key} type="button" variant="outline" onClick={() => onChange([structuredClone(profile)])}>加入 {profile.name}</Button>)}{!presets?.length && <p role="status" className="text-sm text-muted-foreground">服务端没有返回可加入的注册候选，请重新读取配置。</p>}</>}</fieldset>
}
