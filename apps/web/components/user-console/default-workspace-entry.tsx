"use client"

import { useEffect } from "react"
import { useRouter } from "next/navigation"
import { useDefaultWorkspace } from "@/components/auth/default-workspace-context"
import { Button } from "@/components/ui/button"
import { userWorkspacePath } from "@/lib/user-surface"

type Section = "ai" | "ai/runs" | "credits" | "billing"

export function DefaultWorkspaceEntry({ locale, section }: { locale: string; section: Section }) {
  const { status, workspace, retry } = useDefaultWorkspace()
  const router = useRouter()
  const english = locale === "en-US"

  useEffect(() => {
    if (status === "ready" && workspace) {
      router.replace(userWorkspacePath(locale, workspace.id, section) + window.location.search + window.location.hash)
    }
  }, [locale, router, section, status, workspace])

  return <main className="mx-auto grid max-w-lg gap-3 px-6 py-12">
    {status === "error" ? <>
      <p role="alert">{english ? "Your default workspace could not be opened." : "暂时无法打开默认空间。"}</p>
      <Button className="w-fit" variant="outline" onClick={retry}>{english ? "Retry" : "重试"}</Button>
    </> : <p role="status">{english ? "Opening your workspace…" : "正在打开工作空间…"}</p>}
  </main>
}
