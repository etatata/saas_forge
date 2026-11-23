import type { components } from "./schema.d.ts"

export type PreferenceValue = string
export type PreferenceValues = Record<string, string>
export type PreferenceCombination = { aspectRatio: string; duration: string; resolution: string }
export type PreferenceChoice = { described: string; selected: string }
export type PreferenceChoices = Record<string, PreferenceChoice>
export type PreferenceMatrix = {
  supported: Record<string, readonly string[]>
  recommended: Record<string, string>
  combinations: readonly PreferenceCombination[]
}
export type PreferenceConflict = { field: string; kind: "conflict" | "unsupported"; value: string; promptValue?: string; message: string; options: readonly string[]; resolved: boolean }
export type PreferenceEvaluation = { preferences: PreferenceValues; candidates: PreferenceValues; sources: Record<string, "prompt" | "explicit" | "recommended" | "unknown">; conflicts: PreferenceConflict[]; requiresConfirmation: boolean; supportKnown: boolean; canApply: boolean }

export const preferenceFields = ["aspectRatio", "duration", "resolution"] as const
export const preferenceLabels: Record<string, string> = { aspectRatio: "比例", duration: "时长", resolution: "分辨率" }
const automatic = (field: string, value: string) => field === "duration" ? value === "smart_duration" : value === "auto"
const same = (a: PreferenceCombination, b: Record<string, string>) => preferenceFields.every(field => a[field] === b[field])

export function preferenceMatrix(support: components["schemas"]["CreativePreferenceSupport"] | null | undefined): PreferenceMatrix | undefined {
  if (support?.status !== "supported" || !support.recommended || !/^[0-9a-f]{64}$/.test(support.digest ?? "") || support.combinations.length === 0 || support.combinations.length > 128) return
  if (support.combinations.some(combo => preferenceFields.some(field => typeof combo[field] !== "string" || !combo[field] || combo[field].length > 32)) || !support.combinations.some(combo => same(combo, support.recommended!))) return
  return {
    combinations: support.combinations,
    recommended: { ...support.recommended },
    supported: Object.fromEntries(preferenceFields.map(field => [field, [field === "duration" ? "smart_duration" : "auto", ...new Set(support.combinations.map(combo => combo[field]))]])),
  }
}

function promptValues(prompt: string): PreferenceValues {
  const values: PreferenceValues = {}
  const ratio = prompt.match(/(?:^|[^0-9])([0-9]{1,2}:[0-9]{1,2})(?:[^0-9]|$)/)?.[1]
  const seconds = prompt.match(/(?:^|[^0-9.])([0-9]{1,3}(?:\.[0-9]{1,3})?)\s*(?:秒|s(?:econds?)?)(?:[^a-z0-9]|$)/i)?.[1]
  const resolution = prompt.match(/(?:^|[^a-z0-9])(480p|720p|1080p|4k)(?:[^a-z0-9]|$)/i)?.[1]
  if (ratio) values.aspectRatio = ratio
  if (seconds) values.duration = `${Number(seconds)}s`
  if (resolution) values.resolution = resolution.toLowerCase()
  return values
}

export function defaultPreferences(): PreferenceValues {
  return { aspectRatio: "auto", duration: "smart_duration", resolution: "auto" }
}

export function evaluatePreferences({ prompt, explicit, matrix, resolutions = {} }: { prompt: string; explicit: PreferenceValues; matrix?: PreferenceMatrix; resolutions?: PreferenceChoices }): PreferenceEvaluation {
  const candidates = { ...defaultPreferences(), ...explicit }
  const fromPrompt = promptValues(prompt)
  const supportKnown = Boolean(matrix?.combinations.length && preferenceFields.every(field => matrix.recommended[field]))
  const preferences: PreferenceValues = {}
  const sources: PreferenceEvaluation["sources"] = {}
  const conflicts: PreferenceConflict[] = []
  for (const field of preferenceFields) {
    const value = candidates[field]
    if (!automatic(field, value)) { preferences[field] = value; sources[field] = "explicit" }
    else if (fromPrompt[field]) { preferences[field] = fromPrompt[field]; sources[field] = "prompt" }
    else { preferences[field] = supportKnown ? matrix!.recommended[field] : value; sources[field] = supportKnown ? "recommended" : "unknown" }
  }
  if (!supportKnown) return { preferences, candidates, sources, conflicts, requiresConfirmation: true, supportKnown: false, canApply: false }
  const combinations = matrix!.combinations
  const supported = combinations.some(combo => same(combo, preferences))
  for (const field of preferenceFields) {
    const value = preferences[field]
    const options = matrix!.supported[field] ?? []
    if (!options.includes(value)) conflicts.push({ field, kind: "unsupported", value, message: `${preferenceLabels[field]} ${value} 当前不支持，请明确改选。`, options, resolved: false })
    if (sources[field] !== "explicit" || !fromPrompt[field] || fromPrompt[field] === value) continue
    const described = fromPrompt[field]
    const alternative = { ...preferences, [field]: described }
    const bothSupported = supported && combinations.some(combo => same(combo, alternative))
    const choice = resolutions[field]
    conflicts.push({ field, kind: bothSupported ? "conflict" : "unsupported", value, promptValue: described, message: bothSupported ? `描述为 ${described}，手动选择为 ${value}，请选择采用哪一个。` : `描述的${preferenceLabels[field]} ${described} 与当前组合不兼容，请修改描述或规格。`, options, resolved: bothSupported && choice?.described === described && choice.selected === value })
  }
  if (!supported && conflicts.length === 0) conflicts.push({ field: "combination", kind: "unsupported", value: preferenceFields.map(field => preferences[field]).join(" · "), message: "各单值可用，但当前组合不支持，请改选已发布组合。", options: [], resolved: false })
  const canApply = supported && conflicts.every(conflict => conflict.resolved)
  return { preferences, candidates, sources, conflicts, requiresConfirmation: !canApply, supportKnown: true, canApply }
}
