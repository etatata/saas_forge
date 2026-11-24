const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/
const ordinal = /^[1-9][0-9]{0,18}$/

type Search = Record<string, string | string[] | undefined>

export function workHistoryLocation({ worksAfter, historyWork, historyAfter }: Search) {
  const selected = typeof historyWork === "string" && uuid.test(historyWork) ? historyWork : ""
  return {
    worksAfter: typeof worksAfter === "string" && uuid.test(worksAfter) ? worksAfter : "",
    historyWork: selected,
    historyAfter: selected && typeof historyAfter === "string" && ordinal.test(historyAfter) ? historyAfter : "",
  }
}

export function worksReturnURL(workspaceId: string, location: Search) {
  const path = `/w/${encodeURIComponent(workspaceId)}/works`
  const query = new URLSearchParams()
  for (const [name, value] of Object.entries(workHistoryLocation(location))) {
    if (value) query.set(name, value)
  }
  return query.size ? `${path}?${query}` : path
}
