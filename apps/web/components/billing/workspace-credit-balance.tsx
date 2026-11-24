"use client"

import { useEffect, useState } from "react"
import { useMerchantSessionScope } from "@/components/auth/merchant-session-context"
import { readMerchantCreditUsage } from "../../../../packages/api-client/src/billing-usage"

export function WorkspaceCreditBalance({ workspaceId }: { workspaceId: string }) {
  const scope = useMerchantSessionScope()
  return <CreditBalance key={JSON.stringify([scope, workspaceId])} workspaceId={workspaceId} scope={scope} />
}

function CreditBalance({ workspaceId, scope }: { workspaceId: string; scope: string }) {
  const [balance, setBalance] = useState<string>()

  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void readMerchantCreditUsage(workspaceId, new URLSearchParams({ limit: "1" }), controller.signal).then(report => {
      if (!controller.signal.aborted) setBalance(report.wallet.available)
    }).catch(() => {})
    return () => controller.abort()
  }, [scope, workspaceId])

  if (balance === undefined) return null
  return (
    <a className="inline-flex rounded-full border px-3 py-1 text-sm" href={`/w/${encodeURIComponent(workspaceId)}/billing`}>
      可用余额 {new Intl.NumberFormat("zh-CN").format(BigInt(balance))} Credits
    </a>
  )
}
