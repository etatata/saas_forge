export type CallSearchParams = Record<string, string | string[] | undefined>

const fields = ["fromDate", "beforeDate", "timeZone", "workspaceId", "jobId", "cursor", "costPurpose"] as const

export function callListQuery(values: CallSearchParams) {
  const query = new URLSearchParams()
  for (const field of fields) {
    const value = values[field]
    if (typeof value === "string" && value) query.set(field, value)
  }
  return query
}
