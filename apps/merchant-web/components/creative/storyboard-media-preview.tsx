"use client"

import Image from "next/image"
import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { siteBlob } from "../../../../packages/api-client/src/auth"
import { creativeAccessLost, creativeError } from "../../../../packages/api-client/src/creative-errors"

type PreviewState =
  | { kind: "closed" | "loading" }
  | { kind: "ready"; url: string }
  | { kind: "error"; message: string }

export function StoryboardMediaPreview({ path, kind, title, onAccessLost }: {
  path: string
  kind: "image" | "audio"
  title: string
  onAccessLost: (error: unknown) => void
}) {
  const [state, setState] = useState<PreviewState>({ kind: "closed" })
  const request = useRef<AbortController | null>(null)
  const objectUrl = useRef<string | null>(null)
  const action = kind === "image" ? "预览关键帧" : "试听原音轨"

  function release() {
    request.current?.abort()
    if (objectUrl.current) URL.revokeObjectURL(objectUrl.current)
    objectUrl.current = null
  }

  useEffect(() => release, [])

  async function open() {
    const current = new AbortController()
    request.current = current
    setState({ kind: "loading" })
    try {
      const blob = await siteBlob(path, current.signal)
      if (current.signal.aborted) return
      if (blob.type !== (kind === "image" ? "image/png" : "audio/wav")) throw new Error("Unexpected media type")
      const url = URL.createObjectURL(blob)
      objectUrl.current = url
      setState({ kind: "ready", url })
    } catch (error) {
      if (current.signal.aborted) return
      setState({ kind: "error", message: creativeError(error, kind === "image" ? "关键帧" : "原音轨", "读取") })
      if (creativeAccessLost(error)) onAccessLost(error)
    }
  }

  return (
    <div className="mt-2 space-y-2">
      {state.kind === "ready" ? (
        <Button size="sm" variant="outline" onClick={() => {
          release()
          setState({ kind: "closed" })
        }}>关闭{kind === "image" ? "关键帧预览" : "试听"}</Button>
      ) : (
        <Button size="sm" variant="outline" disabled={state.kind === "loading"} onClick={() => void open()}>
          {state.kind === "loading" ? "正在读取…" : state.kind === "error" ? `重试${action}` : action}
        </Button>
      )}
      {state.kind === "error" && <p role="alert" className="text-sm text-destructive">{state.message}</p>}
      {state.kind === "ready" && (kind === "image" ? (
        <Image unoptimized src={state.url} alt={title} width={320} height={320} className="h-auto max-h-72 w-auto max-w-full rounded-md object-contain" />
      ) : (
        <audio controls src={state.url} aria-label={title} className="w-full max-w-md" />
      ))}
    </div>
  )
}
