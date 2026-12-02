"use client"

import { transferWorkspaceFile } from "../../../../packages/api-client/src/workspace-file-transfer"

import { useEffect, useMemo, useRef, useState } from "react"
import { useTranslations } from "next-intl"
import { Button } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { createWorkspaceFilesAPI, type WorkspaceFile } from "../../../../packages/api-client/src/workspace-files"

export function WorkspaceFiles({ workspaceId }: { workspaceId: string; locale?: string }) {
  const t = useTranslations("workspace.files")
  const api = useMemo(() => createWorkspaceFilesAPI(workspaceId), [workspaceId])
  const [files, setFiles] = useState<WorkspaceFile[] | null>(null)
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState<{ file: WorkspaceFile; url: string } | null>(null)
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const [busy, setBusy] = useState(false)
  const [progress, setProgress] = useState(0)
  const lifetime = useRef<AbortController | null>(null)
  const transfer = useRef<AbortController | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)

  function message(error: unknown) {
    if (error instanceof AuthError) {
      if (error.code === "FILE_MISSING") return t("missing")
      if (error.code === "STORAGE_MAINTENANCE") return t("maintenance")
      if (error.code === "FILE_INTEGRITY") return t("integrity")
    }
    return t("failure")
  }

  useEffect(() => {
    const controller = new AbortController()
    lifetime.current = controller
    void api
      .list(controller.signal)
      .then(result => setFiles(result.items))
      .catch(() => {
        if (!controller.signal.aborted) setError(t("failure"))
      })
    return () => {
      controller.abort()
      transfer.current?.abort()
    }
  }, [api, t])

  async function refresh() {
    setError("")
    const result = await api.list(lifetime.current?.signal)
    setFiles(result.items)
  }

  async function upload() {
    if (!file || transfer.current) return
    const controller = new AbortController()
    transfer.current = controller
    setBusy(true)
    setProgress(0)
    setError("")
    setNotice("")
    try {
      await transferWorkspaceFile(api, file, controller.signal, setProgress)
      setNotice(t("ready"))
      setFile(null)
      if (fileInput.current) fileInput.current.value = ""
      await refresh()
    } catch (error) {
      if (!controller.signal.aborted) setError(message(error))
    } finally {
      transfer.current = null
      setBusy(false)
    }
  }

  async function act(item: WorkspaceFile, intent: "preview" | "download" | "delete") {
    setError("")
    setNotice("")
    try {
      if (intent === "delete") {
        if (!window.confirm(t("confirm"))) return
        await api.remove(item.id, lifetime.current?.signal)
        if (preview?.file.id === item.id) setPreview(null)
        await refresh()
      } else {
        const { url } = await api.access(item.id, intent, lifetime.current?.signal)
        if (intent === "preview") setPreview({ file: item, url })
        else {
          const link = document.createElement("a")
          link.href = url
          link.download = item.name
          link.rel = "noreferrer"
          link.click()
        }
      }
    } catch (error) {
      setError(message(error))
    }
  }

  return (
    <section aria-labelledby="workspace-files-title" className="space-y-4 rounded-xl border p-6">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="workspace-files-title" className="font-semibold">{t("title")}</h2>
        <Button variant="outline" onClick={() => void refresh().catch(error => setError(message(error)))}>{t("refresh")}</Button>
      </header>
      <div className="flex flex-wrap items-center gap-3">
        <label>{t("select")} <input type="file" ref={fileInput} disabled={busy} onChange={event => setFile(event.target.files?.[0] ?? null)} /></label>
        <Button disabled={!file || busy} onClick={() => void upload()}>{t("upload")}</Button>
        {busy && <>
          <progress value={progress} max={100} aria-label={t("upload")} />
          <Button variant="outline" onClick={() => transfer.current?.abort()}>{t("cancel")}</Button>
        </>}
      </div>
      {error && <p role="alert">{error}</p>}
      {notice && <p role="status">{notice}</p>}
      {files === null ? (
        !error && <p role="status">{t("load")}</p>
      ) : files.length === 0 ? (
        <p>{t("empty")}</p>
      ) : (
        <ul className="divide-y">
          {files.map(item => <li key={item.id} className="flex flex-wrap items-center gap-3 py-2">
            <span className="mr-auto break-all">{item.name}</span>
            {/^(image\/(png|jpeg|gif|webp|avif)|video\/)/.test(item.contentType) && <Button variant="outline" onClick={() => void act(item, "preview")}>{item.contentType.startsWith("video/") ? t("play") : t("preview")}</Button>}
            <Button variant="outline" onClick={() => void act(item, "download")}>{t("download")}</Button>
            <Button variant="outline" onClick={() => void act(item, "delete")}>{t("remove")}</Button>
          </li>)}
        </ul>
      )}
      {preview && <div className="space-y-2">
        <Button variant="outline" onClick={() => setPreview(null)}>{t("close")}</Button>
        {preview.file.contentType.startsWith("video/") ? <video className="max-h-96 max-w-full" controls preload="metadata" src={preview.url} aria-label={preview.file.name} /> : <img className="max-h-96 max-w-full" src={preview.url} alt={preview.file.name} referrerPolicy="no-referrer" />}
      </div>}
    </section>
  )
}
