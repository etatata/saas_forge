"use client"
import { useEffect, useState } from "react"
import { useTranslations } from "next-intl"
import { ShieldAlert } from "lucide-react"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"

export function RestrictionNotice() {
  const t = useTranslations("workspace.restriction")
  return (
    <p role="status" className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm leading-6">
      <ShieldAlert className="mt-0.5 size-4 shrink-0 text-destructive" />
      <span>{t("description")}</span>
    </p>
  )
}

// Read failures leave the flag off; the server still rejects restricted actions.
export function useWorkspaceRestricted(workspaceId: string) {
  const [restricted, setRestricted] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    workspaceAPI.get(workspaceId, request.signal).then(workspace => setRestricted(workspace.restricted), () => {})
    return () => request.abort()
  }, [workspaceId])
  return restricted
}
