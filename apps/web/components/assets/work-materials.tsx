"use client"

import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { useMerchantSessionScope } from "@/components/auth/merchant-session-context"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { listWorkMaterials, type WorkMaterialPage } from "../../../../packages/api-client/src/works"

export function WorkMaterials({ workspaceId }: { workspaceId: string }) {
  const scope = useMerchantSessionScope()
  return scope ? <WorkMaterialsList key={`${scope}:${workspaceId}`} workspaceId={workspaceId} /> : null
}

function WorkMaterialsList({ workspaceId }: { workspaceId: string }) {
  const [page, setPage] = useState<WorkMaterialPage>()
  const [failed, setFailed] = useState(false)
  const [pending, setPending] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const more = useRef<AbortController | null>(null)
  useEffect(() => {
    const request = new AbortController()
    void listWorkMaterials(workspaceId, null, request.signal).then(result => {
      if (!request.signal.aborted) setPage(result)
    }).catch(error => {
      if (request.signal.aborted) return
      setFailed(true)
      notifyCreativeSessionLoss(error)
    })
    return () => request.abort()
  }, [workspaceId, attempt])
  useEffect(() => () => more.current?.abort(), [])

  async function loadMore(after: string) {
    if (more.current) return
    const request = new AbortController()
    more.current = request
    setPending(true)
    setFailed(false)
    try {
      const result = await listWorkMaterials(workspaceId, after, request.signal)
      if (!request.signal.aborted) setPage(previous => ({ ...result, items: [...(previous?.items ?? []), ...result.items] }))
    } catch (error) {
      if (request.signal.aborted) return
      if (creativeAccessLost(error)) setPage(undefined)
      setFailed(true)
      notifyCreativeSessionLoss(error)
    } finally {
      more.current = null
      if (!request.signal.aborted) setPending(false)
    }
  }

  if (!failed && !page?.items.length) return null
  return <section id="work-materials" aria-label="成片素材" className="space-y-3 rounded-xl border p-4">
    <h2 className="font-semibold">成片素材</h2>
    {!!page?.items.length && <ul className="divide-y">
      {page.items.map(item => <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
        <span>成片 {item.workVersionId.slice(0, 8)} · {new Date(item.createdAt).toLocaleString()}</span>
        <a className="underline" href={`/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(item.projectId)}/review?version=${encodeURIComponent(item.workVersionId)}`}>打开原作品版本</a>
      </li>)}
    </ul>}
    {failed && <p role="alert" className="text-sm text-destructive">暂时无法读取成片素材。</p>}
    {failed && !page && <Button size="sm" variant="outline" onClick={() => { setFailed(false); setAttempt(value => value + 1) }}>重试</Button>}
    {page?.nextCursor && <Button size="sm" variant="outline" disabled={pending} onClick={() => void loadMore(page.nextCursor!)}>加载更多成片素材</Button>}
  </section>
}
