"use client"

import { useState } from "react"
import { Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { MaterialUpload } from "../../../../packages/api-client/src/materials"
import type { ReferenceCandidate } from "../../../../packages/api-client/src/reference-picker-store"
import type {
  StoryboardAudio,
  StoryboardContent,
} from "../../../../packages/api-client/src/storyboard-documents"
import { storyboardUploadedAudioUrl } from "../../../../packages/api-client/src/storyboard-documents"
import { exactAudioSource } from "../../../../packages/api-client/src/storyboard-timeline"
import { ReferencePicker } from "./reference-picker"
import { StoryboardMediaPreview } from "./storyboard-media-preview"

const roles = {
  narration: "旁白",
  background_music: "背景音乐",
  sound_effect: "音效",
} as const
const field = "grid gap-2 text-sm"
type Props = {
  workspaceId: string
  projectId: string
  savedRevision?: string
  content: StoryboardContent
  files: MaterialUpload[]
  onEdit: (content: StoryboardContent) => void
  onAccessLost: (error: unknown) => void
}

export function StoryboardAudioTracks({
  workspaceId,
  projectId,
  savedRevision,
  content,
  files,
  onEdit,
  onAccessLost,
}: Props) {
  const [error, setError] = useState("")
  const modern = content.schemaVersion === 2
  const change = (i: number, patch: Partial<StoryboardAudio>) =>
    onEdit({
      ...content,
      audioTracks: content.audioTracks.map((item, index) =>
        index === i ? { ...item, ...patch } : item
      ),
    })
  function attach(items: ReferenceCandidate[], i?: number) {
    const item = items[0]
    if (!item) return
    const file =
      item.upload ?? files.find((asset) => asset.versionId === item.versionId)
    const exact = exactAudioSource(file)
    if (modern && (!exact || exact.fileVersionId !== item.versionId)) {
      setError("没有可核对的就绪音轨版本与 SHA。请在素材页核对后重新选择。")
      return
    }
    setError("")
    const source = modern && exact ? exact : { fileVersionId: item.versionId }
    if (i !== undefined) {
      change(i, source)
      return
    }
    const track: StoryboardAudio = {
      id: crypto.randomUUID(),
      ...source,
      startMs: "0",
      endMs: content.durationMs,
      offsetMs: "0",
      ...(modern ? { role: "background_music", gainMilli: 1000 } : {}),
    }
    onEdit({ ...content, audioTracks: [...content.audioTracks, track] })
  }
  return (
    <section className="space-y-4 rounded-2xl border p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-semibold">音轨位置</h2>
        <ReferencePicker
          workspaceId={workspaceId}
          purpose="composition_audio"
          label="＋ 选择合成音轨"
          allowedKinds={["file"]}
          region={content.licenseRegion}
          onApply={attach}
        />
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {content.audioTracks.map((track, i) => {
        const file = files.find(
          (item) => item.versionId === track.fileVersionId
        )
        const initial: ReferenceCandidate[] = file
          ? [
              {
                kind: "file",
                id: file.id,
                versionId: file.versionId,
                name: file.name,
                revision: file.organizationRevision,
                state: file.state,
                mediaKind: file.media?.kind,
                upload: file,
              },
            ]
          : []
        return (
          <article key={track.id} className="space-y-3 rounded-lg border p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="min-w-0">
                <p className="text-sm">
                  {file?.name ?? "已保存音轨（名称待核对）"}
                </p>
                <p className="text-xs break-all text-muted-foreground">
                  精确版本 {track.fileVersionId}
                </p>
              </div>
              <div className="flex gap-2">
                <ReferencePicker
                  workspaceId={workspaceId}
                  purpose="composition_audio"
                  label={`替换音轨 ${i + 1}`}
                  allowedKinds={["file"]}
                  region={content.licenseRegion}
                  initial={initial}
                  onApply={(items) => attach(items, i)}
                />
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`删除音轨 ${i + 1}`}
                  onClick={() =>
                    onEdit({
                      ...content,
                      audioTracks: content.audioTracks.filter(
                        (item) => item.id !== track.id
                      ),
                    })
                  }
                >
                  <Trash2 />
                </Button>
              </div>
            </div>
            {savedRevision && (
              <StoryboardMediaPreview
                key={savedRevision}
                path={storyboardUploadedAudioUrl(workspaceId, projectId, savedRevision, track.id)}
                kind="audio"
                title={file?.name ?? `原音轨 ${i + 1}`}
                onAccessLost={onAccessLost}
              />
            )}
            <div className="grid gap-3 sm:grid-cols-3">
              {(
                [
                  ["startMs", "开始"],
                  ["endMs", "结束"],
                  ["offsetMs", "源偏移"],
                ] as const
              ).map(([key, label]) => (
                <label key={key} className={field}>
                  {label}（毫秒）
                  <Input
                    inputMode="numeric"
                    value={track[key]}
                    onValueChange={(value) => change(i, { [key]: value })}
                  />
                </label>
              ))}
            </div>
            {modern && (
              <div className="grid gap-3 sm:grid-cols-2">
                <label className={field}>
                  音轨用途
                  <select
                    className="h-9 rounded-lg border bg-background px-3"
                    value={track.role}
                    onChange={(event) => {
                      const role = event.target.value as keyof typeof roles
                      if (Object.hasOwn(roles, role)) change(i, { role })
                    }}
                  >
                    {Object.entries(roles).map(([key, label]) => (
                      <option key={key} value={key}>
                        {label}
                      </option>
                    ))}
                  </select>
                </label>
                <label className={field}>
                  增益（0 为静音，1000 为原音量）
                  <Input
                    type="number"
                    min={0}
                    max={4000}
                    step={1}
                    value={track.gainMilli ?? ""}
                    onValueChange={(value) => {
                      if (/^\d{1,4}$/.test(value) && Number(value) <= 4000)
                        change(i, { gainMilli: Number(value) })
                    }}
                  />
                </label>
              </div>
            )}
          </article>
        )
      })}
    </section>
  )
}
