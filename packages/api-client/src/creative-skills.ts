import { siteJSON } from "./auth.ts"

export type CreativeSkill = {
  id: string
  code: string
  versionId: string
  version: number
  workflow: string
  name: string
  description: string
  favorite: boolean
  available: boolean
}

const root = (wid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}`
const id = (value: string) => encodeURIComponent(value)

export const creativeSkillsAPI = {
  search: async (wid: string, query = "", signal?: AbortSignal) => {
    const search = query.trim()
    const suffix = search ? `?q=${encodeURIComponent(search)}` : ""
    return await siteJSON("merchant", `${root(wid)}/creative-skills${suffix}`, "GET", undefined, {}, signal) as CreativeSkill[]
  },
  favorite: async (wid: string, skillId: string, signal?: AbortSignal) =>
    await siteJSON("merchant", `${root(wid)}/creative-skills/${id(skillId)}/favorite`, "POST", {}, {}, signal) as void,
}
