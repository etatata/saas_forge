"use client"

import { useEffect, useState } from "react"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { readUserCreditUsage } from "../../../../packages/api-client/src/billing-usage"
import { userWorkspacePath } from "@/lib/user-surface"

export function WorkspaceCreditBalance({ workspaceId }: { workspaceId: string }) {
  const scope = useUserSessionScope()
  return <CreditBalance key={JSON.stringify([scope, workspaceId])} workspaceId={workspaceId} scope={scope} />
}

function CreditBalance({ workspaceId, scope }: { workspaceId: string; scope: string }) {
  const [balance, setBalance] = useState<string>()

  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void readUserCreditUsage(workspaceId, new URLSearchParams({ limit: "1" }), controller.signal).then(report => {
      if (!controller.signal.aborted) setBalance(report.wallet.available)
    }).catch(() => {})
    return () => controller.abort()
  }, [scope, workspaceId])

  if (balance === undefined) return null
  return (
    <a className="inline-flex rounded-full border px-3 py-1 text-sm" href={userWorkspacePath("zh-CN", workspaceId, "billing")}>
      可用余额 {new Intl.NumberFormat("zh-CN").format(BigInt(balance))} Credits
    </a>
  )
}
