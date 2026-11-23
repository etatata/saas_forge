import type { components } from "./schema.d.ts"
import { AuthError, siteJSON } from "./auth.ts"
type Schemas = components["schemas"]
export type CatalogLocale = Schemas["CatalogLocale"]
export type CatalogPublicationState = Schemas["CatalogPublicationState"]
export type CatalogMissingItem = Schemas["CatalogMissingItem"]
export type SkillDraft = Schemas["SkillDraft"]
export type SkillInput = Schemas["SkillInput"]
export type SkillConfirmation = Schemas["SkillConfirmation"]
export type SkillSummary = Schemas["SkillSummary"]
export type SkillPage = Schemas["SkillPage"]
export type SkillDetail = Schemas["SkillDetail"]
export type SkillVersion = Schemas["SkillVersion"]
export type SkillPreview = Schemas["SkillPreview"]
export type SkillOptions = Schemas["SkillOptions"]

/** Publication refused before any change; `missing` lists every unmet requirement. */
export class CatalogPublishBlockedError extends AuthError {
  missing: CatalogMissingItem[]
  constructor(missing: CatalogMissingItem[]) { super("CATALOG_PUBLISH_BLOCKED"); this.missing = missing }
}

const base = "/api/v1/admin/catalog"
const id = (value: string) => encodeURIComponent(value)
const get = async <T>(path: string, signal?: AbortSignal) => await siteJSON("admin", path, "GET", undefined, {}, signal) as T
const post = async <T>(path: string, body: unknown, signal?: AbortSignal) => await siteJSON("admin", path, "POST", body, {}, signal) as T

async function publish(path: string, body: Schemas["SkillPublishInput"], signal?: AbortSignal): Promise<SkillDetail> {
  let missing: CatalogMissingItem[] | null = null
  const transport: typeof fetch = async (input, init) => {
    const response = await fetch(input, init)
    if (response.status === 422) {
      const error = await response.clone().json().catch(() => null)
      if (error?.code === "CATALOG_PUBLISH_BLOCKED" && Array.isArray(error.details)) missing = error.details
    }
    return response
  }
  try { return await siteJSON("admin", path, "POST", body, {}, signal, transport) as SkillDetail } catch (error) {
    if (missing && error instanceof AuthError && error.code === "CATALOG_PUBLISH_BLOCKED") throw new CatalogPublishBlockedError(missing)
    throw error
  }
}

export type SkillFilter = { search: string; publication: CatalogPublicationState | "" }

export const catalogAPI = {
  dependencies: (skillId: string, signal?: AbortSignal) => get<Schemas["CatalogTemplateDependency"][]>(`${base}/skills/${id(skillId)}/template-dependencies`, signal),
  setStatus: (skillId: string, status: Schemas["CatalogObjectStatus"], reason: string, signal?: AbortSignal) => post<Schemas["CatalogSkillStatusResult"]>(`${base}/skills/${id(skillId)}/status`, { status, reason } satisfies Schemas["CatalogSkillStatusInput"], signal),
  options: (signal?: AbortSignal) => get<SkillOptions>(`${base}/skill-options`, signal),
  skills: (filter: SkillFilter, cursor: string | null, signal?: AbortSignal) => {
    const q = new URLSearchParams({ limit: "20" })
    if (filter.search) q.set("q", filter.search)
    if (filter.publication) q.set("publication", filter.publication)
    if (cursor) q.set("cursor", cursor)
    return get<SkillPage>(`${base}/skills?${q}`, signal)
  },
  skill: (skillId: string, signal?: AbortSignal) => get<SkillDetail>(`${base}/skills/${id(skillId)}`, signal),
  preview: (skillId: string, versionId: string, signal?: AbortSignal) => get<SkillPreview>(`${base}/skills/${id(skillId)}/versions/${id(versionId)}/preview`, signal),
  create: (code: string, draft: SkillDraft, signal?: AbortSignal) => post<SkillDetail>(`${base}/skills`, { code, draft } satisfies Schemas["SkillCreateInput"], signal),
  saveDraft: (skillId: string, expectedRevision: string, draft: SkillDraft, signal?: AbortSignal) => post<SkillDetail>(`${base}/skills/${id(skillId)}/versions`, { expectedRevision, draft } satisfies Schemas["SkillDraftInput"], signal),
  publish: (skillId: string, expectedRevision: string, versionId: string, signal?: AbortSignal) => publish(`${base}/skills/${id(skillId)}/publish`, { expectedRevision, versionId }, signal),
}

export const canConfigureCatalog = (permissions: readonly string[]) => permissions.includes("catalog.read") && permissions.includes("catalog.configure")
export const canPublishSkills = (permissions: readonly string[]) => permissions.includes("catalog.read") && permissions.includes("skill.publish")

export const localeLabels: Record<CatalogLocale, string> = { "zh-CN": "简体中文", en: "English" }

export function emptySkillDraft(locales: readonly CatalogLocale[]): SkillDraft {
  return { workflow: null, capabilities: [], display: Object.fromEntries(locales.map(locale => [locale, { name: "", description: "" }])), inputs: [], confirmations: [] }
}

const publicationLabels: Record<CatalogPublicationState, string> = { unpublished: "未发布", published: "已发布", changed: "有未发布修改" }
export const publicationLabel = (state: CatalogPublicationState) => publicationLabels[state]

const copyFields: Record<string, string> = { name: "名称", description: "简介", inputs: "输入要求", confirmations: "确认节点" }
function copyField(field: string) {
  const [locale, part, key] = field.split(".")
  const where = localeLabels[locale as CatalogLocale] ?? locale
  return `${where}「${copyFields[part] ?? part}${key ? ` ${key}` : ""}」`
}

/** Readable Chinese for one missing item; unknown codes keep their code visible. */
export function describeMissing(item: CatalogMissingItem): string {
  const field = item.field ?? ""
  switch (item.code) {
    case "code_invalid": return "技能标识不符合规则"
    case "workflow_missing": return "未选择执行规则"
    case "workflow_unregistered": return `执行规则 ${field} 未在代码中注册`
    case "inputs_missing": return "至少需要一项输入要求"
    case "confirmations_missing": return "至少需要一个确认节点"
    case "copy_missing": return `缺少 ${copyField(field)} 文案`
    case "capabilities_missing": return "未选择所需能力"
    case "capability_unpublished": return `能力 ${field} 未发布`
    case "route_missing": return `能力 ${field} 没有已发布的路由`
    case "tier_price_missing": return `能力 ${field} 的档位没有已发布价格`
    case "marketing_plan_unavailable": return "总报价配置校验暂不可用"
    case "marketing_plan_tier_unavailable": return `总报价的${({ script: "脚本", keyframe: "关键帧", video: "镜头", voice: "配音" } as Record<string, string>)[field] ?? field}档位缺少有效发布、路由或价格`
    case "marketing_plan_capability": return "总报价档位与对应阶段或本技能声明的能力不匹配，请核对执行规则与档位"
    case "marketing_plan_metering": return "总报价的规格或计量单位与所选档位不匹配"
    default: return field ? `${item.code}（${field}）` : item.code
  }
}
