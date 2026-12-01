"use client"

import { useEffect } from "react"
import { useRouter } from "next/navigation"
import { useDefaultWorkspace } from "@/components/auth/default-workspace-context"
import { Button } from "@/components/ui/button"
import { userWorkspacePath } from "@/lib/user-surface"
import { useTranslations } from "next-intl"

type Section = "ai" | "ai/runs" | "credits" | "billing"

export function DefaultWorkspaceEntry({ locale, section }: { locale: string; section: Section }) {
  const { status, workspace, retry } = useDefaultWorkspace()
  const router = useRouter()
  const t = useTranslations("userConsole")

  useEffect(() => {
    if (status === "ready" && workspace) {
      router.replace(userWorkspacePath(locale, workspace.id, section) + window.location.search + window.location.hash)
    }
  }, [locale, router, section, status, workspace])

  return <main className="mx-auto grid max-w-lg gap-3 px-6 py-12">
    {status === "error" ? <>
      <p role="alert">{t("defaultWorkspaceFailed")}</p>
      <Button className="w-fit" variant="outline" onClick={retry}>{t("retry")}</Button>
    </> : <p role="status">{t("openingWorkspace")}</p>}
  </main>
}
