"use client"
import { useEffect, useState } from "react"
import { ShieldAlert } from "lucide-react"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"

export function RestrictionNotice() {
  return (
    <p role="status" className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm leading-6">
      <ShieldAlert className="mt-0.5 size-4 shrink-0 text-destructive" />
      <span>该空间已被平台限制，暂不能新建上传等付费或生成操作；已有内容仍可查看和导出。如有疑问请联系平台客服。</span>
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
