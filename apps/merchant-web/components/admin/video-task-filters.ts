export const videoTaskTextFilters = [
  ["workspaceId", "空间 ID"], ["actorId", "发起人 ID"], ["taskId", "任务 ID"],
  ["projectId", "项目 ID"], ["skillId", "技能 ID"], ["failureReason", "原始失败代码"],
] as const

const filterNames = [
  "fromDate", "beforeDate", "timeZone", "status", "failurePhase", "failureCause", "costPurpose",
  ...videoTaskTextFilters.map(([name]) => name),
]

export type VideoTaskSearchParams = Record<string, string | string[] | undefined>

export function videoTaskFilterQuery(values: VideoTaskSearchParams | FormData) {
  const query = new URLSearchParams()
  for (const name of filterNames) {
    const value = values instanceof FormData ? values.get(name) : values[name]
    if (typeof value === "string" && value.trim()) query.set(name, value.trim())
  }
  if (!query.has("fromDate") && !query.has("beforeDate")) query.delete("timeZone")
  return query.toString()
}
