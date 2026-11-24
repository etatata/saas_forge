"use client"

import { useEffect, useState } from "react"
import { Plus, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { StoryboardDocumentStore } from "../../../../packages/api-client/src/storyboard-document-store"
import type { MaterialUpload } from "../../../../packages/api-client/src/materials"
import type {
  NarrationSentence,
  StoryboardAudio,
  StoryboardCaptionCue,
} from "../../../../packages/api-client/src/storyboard-documents"
import {
  narrationTranscript,
  sourceSentences,
} from "../../../../packages/api-client/src/storyboard-timeline"

type State = ReturnType<StoryboardDocumentStore["snapshot"]>
type Props = {
  store: StoryboardDocumentStore
  state: State
  files: MaterialUpload[]
  disabled: boolean
}
type Row = NarrationSentence & { key: number }
type Draft = {
  rows: Row[]
  counter: number
  transcript: string
  method: "imported_timestamps" | "manual_correction"
  importText: string
}
const empty = (key: number): Row => ({ key, startMs: "", endMs: "", text: "" })

function originalDraft(state: State, track: StoryboardAudio): Draft {
  const saved = sourceSentences(state.content, track)
  const rows = saved.length
    ? saved.map((item, key) => ({ ...item, key }))
    : [empty(0)]
  return {
    rows,
    counter: rows.length,
    transcript: narrationTranscript(state.content, track),
    method: saved.length ? "manual_correction" : "imported_timestamps",
    importText: "",
  }
}

export function StoryboardNarration(props: Props) {
  const { state, files, store } = props
  const [selected, setSelected] = useState("")
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const tracks = state.content.audioTracks.filter(
    (track) => track.role === "narration"
  )
  const selectedId = state.narrationPending?.trackId || selected
  const track = tracks.find((item) => item.id === selectedId) ?? tracks[0]
  const hasDrafts = tracks.some((item) => drafts[item.id] !== undefined)
  useEffect(() => {
    if (!hasDrafts) return
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ""
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [hasDrafts])

  function clearDraft(trackId: string) {
    setDrafts((current) => {
      const next = { ...current }
      delete next[trackId]
      return next
    })
  }
  async function recover() {
    const pending = state.narrationPending
    if (pending && (await store.recoverNarration())) clearDraft(pending.trackId)
  }

  if (state.content.schemaVersion !== 2 && !state.narrationPending) return null
  return (
    <section
      aria-labelledby="storyboard-narration"
      className="space-y-4 rounded-2xl border p-5"
    >
      <h2 id="storyboard-narration" className="font-semibold">
        句级字幕与旁白
      </h2>
      {state.narrationNotice && (
        <p role="status" className="text-sm">
          {state.narrationNotice}
        </p>
      )}
      {state.narrationError && (
        <p role="alert" className="text-sm text-destructive">
          {state.narrationError}
        </p>
      )}
      {state.narrationPending && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border p-3 text-sm">
          <span>
            原采纳结果待核对 · 目标修订 {state.narrationPending.targetRevision}
          </span>
          <Button
            variant="outline"
            disabled={state.busy}
            onClick={() => void recover()}
          >
            核对原采纳结果
          </Button>
        </div>
      )}
      {track ? (
        <>
          <label className="grid max-w-md gap-2 text-sm">
            旁白音轨
            <select
              className="h-9 rounded-lg border bg-background px-3"
              value={track.id}
              disabled={state.busy || !!state.narrationPending}
              onChange={(event) => {
                store.discardNarrationCandidate()
                setSelected(event.target.value)
              }}
            >
              {tracks.map((item, index) => (
                <option key={item.id} value={item.id}>
                  {files.find((file) => file.versionId === item.fileVersionId)
                    ?.name ?? `已保存旁白 ${index + 1}`}
                </option>
              ))}
            </select>
          </label>
          <NarrationTrackEditor
            key={track.id}
            {...props}
            track={track}
            draft={drafts[track.id] ?? originalDraft(state, track)}
            onDraft={(value) =>
              setDrafts((current) => ({ ...current, [track.id]: value }))
            }
            onAdopt={async () => {
              if (await store.adoptNarration()) clearDraft(track.id)
            }}
          />
        </>
      ) : (
        <p className="text-sm text-muted-foreground">
          为已验证的音轨选择“旁白”用途后，即可核对句级字幕。
        </p>
      )}
    </section>
  )
}

function NarrationTrackEditor({
  state,
  store,
  track,
  disabled,
  draft,
  onDraft,
  onAdopt,
}: Props & {
  track: StoryboardAudio
  draft: Draft
  onDraft: (next: Draft) => void
  onAdopt: () => Promise<void>
}) {
  const { rows, counter, transcript, method, importText } = draft
  const [importError, setImportError] = useState("")
  const candidate =
    state.narrationCandidate?.input.trackId === track.id
      ? state.narrationCandidate
      : null
  const currentCues = (state.content.captionCues ?? []).filter(
    (cue) => cue.audioTrackId === track.id
  )
  const reviewed = state.content.captionAlignments?.some(
    (item) => item.trackId === track.id
  )
  const board = state.board
  const canPreview =
    !!board &&
    !state.dirty &&
    !state.conflict &&
    !disabled &&
    rows.length > 0 &&
    !!transcript.trim()
  const locked = disabled || !!(candidate && state.narrationPending)
  function change(values: Partial<Draft>) {
    store.discardNarrationCandidate()
    setImportError("")
    onDraft({ ...draft, ...values })
  }
  function patch(key: number, field: keyof NarrationSentence, value: string) {
    change({
      rows: rows.map((item) =>
        item.key === key ? { ...item, [field]: value } : item
      ),
    })
  }
  function loadImported() {
    const lines = importText
      .replace(/\r\n/g, "\n")
      .split("\n")
      .filter((line) => line.length > 0)
    const imported: Row[] = []
    if (lines.length > 1000 || importText.length > 256_000) {
      setImportError("导入范围过大，请保留原文字并分开核对不同旁白。")
      return
    }
    for (const line of lines) {
      const [startMs, endMs, ...words] = line.split("\t")
      const text = words.join("\t")
      if (
        !/^(0|[1-9]\d*)$/.test(startMs) ||
        !endMs ||
        !/^(0|[1-9]\d*)$/.test(endMs) ||
        !text.trim()
      ) {
        setImportError(
          "每行须包含源开始毫秒、源结束毫秒和原文字，列之间用制表符分隔。"
        )
        return
      }
      imported.push({ startMs, endMs, text, key: counter + imported.length })
    }
    if (!imported.length) {
      setImportError("请输入至少一条实际时间戳。")
      return
    }
    change({
      counter: counter + imported.length,
      rows: imported,
      method: "imported_timestamps",
    })
  }
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        成片 {track.startMs}–{track.endMs} 毫秒 · 源偏移 {track.offsetMs} 毫秒 ·{" "}
        {reviewed ? "已采纳精确字幕" : "待核对字幕"}
        。源时间戳须来自实际旁白，保留停顿和静音。
      </p>
      <p className="text-xs break-all text-muted-foreground">
        文件版本 {track.fileVersionId} · SHA-256 {track.fileSha256}
      </p>
      <fieldset disabled={locked} className="space-y-4">
        <label className="grid gap-2 text-sm">
          已核对的旁白文字
          <textarea
            className="min-h-16 rounded-lg border bg-background p-3"
            maxLength={16000}
            value={transcript}
            onChange={(event) => change({ transcript: event.target.value })}
          />
        </label>
        <div className="flex flex-wrap items-end gap-3">
          <label className="grid gap-2 text-sm">
            时间戳来源
            <select
              className="h-9 rounded-lg border bg-background px-3"
              value={method}
              onChange={(event) =>
                change({
                  method:
                    event.target.value === "manual_correction"
                      ? "manual_correction"
                      : "imported_timestamps",
                })
              }
            >
              <option value="imported_timestamps">导入实测时间戳</option>
              <option value="manual_correction">人工校正</option>
            </select>
          </label>
          <Button
            variant="outline"
            onClick={() =>
              change({
                ...originalDraft(state, track),
                importText,
                method: "manual_correction",
              })
            }
          >
            载入当前字幕供校正
          </Button>
        </div>
        <details className="rounded-lg border p-3 text-sm">
          <summary className="cursor-pointer">从三列时间戳导入</summary>
          <label className="mt-3 grid gap-2">
            源开始毫秒、源结束毫秒、文字（制表符分隔）
            <textarea
              className="min-h-20 rounded-lg border bg-background p-2"
              maxLength={256000}
              value={importText}
              onChange={(event) => change({ importText: event.target.value })}
            />
          </label>
          <Button className="mt-3" variant="outline" onClick={loadImported}>
            载入时间戳
          </Button>
        </details>
        {importError && (
          <p role="alert" className="text-sm text-destructive">
            {importError}
          </p>
        )}
        {rows.map((row, index) => (
          <div
            key={row.key}
            className="grid items-end gap-3 sm:grid-cols-[1fr_1fr_2fr_auto]"
          >
            <label className="grid gap-2 text-sm">
              句 {index + 1} 源开始（毫秒）
              <Input
                inputMode="numeric"
                value={row.startMs}
                onValueChange={(value) => patch(row.key, "startMs", value)}
              />
            </label>
            <label className="grid gap-2 text-sm">
              源结束（毫秒）
              <Input
                inputMode="numeric"
                value={row.endMs}
                onValueChange={(value) => patch(row.key, "endMs", value)}
              />
            </label>
            <label className="grid gap-2 text-sm">
              文字
              <Input
                value={row.text}
                maxLength={1000}
                onValueChange={(value) => patch(row.key, "text", value)}
              />
            </label>
            <Button
              variant="ghost"
              size="icon"
              aria-label={`移除句 ${index + 1}`}
              onClick={() =>
                change({ rows: rows.filter((item) => item.key !== row.key) })
              }
            >
              <Trash2 />
            </Button>
          </div>
        ))}
        <div className="flex flex-wrap gap-3">
          <Button
            variant="outline"
            disabled={rows.length >= 1000}
            onClick={() =>
              change({ rows: [...rows, empty(counter)], counter: counter + 1 })
            }
          >
            <Plus />
            添加句段
          </Button>
          <Button
            variant="outline"
            disabled={!canPreview}
            onClick={() => {
              if (board)
                void store.previewNarration({
                  expectedRevision: board.revision,
                  expectedProjectRevision: board.projectRevision,
                  trackId: track.id,
                  transcript,
                  method,
                  sentences: rows.map(({ startMs, endMs, text }) => ({
                    startMs,
                    endMs,
                    text,
                  })),
                })
            }}
          >
            预览字幕候选
          </Button>
        </div>
      </fieldset>
      {state.dirty && (
        <p className="text-sm text-muted-foreground">
          先保存分镜，再以保存的音轨和对白核对时间戳。当前输入会保留。
        </p>
      )}
      {candidate ? (
        <div className="space-y-3 rounded-lg border p-3">
          <div className="grid gap-4 sm:grid-cols-2">
            <CueList title="当前字幕" cues={currentCues} />
            <CueList
              title="候选字幕（成片毫秒）"
              cues={candidate.captionCues}
            />
          </div>
          <div className="flex flex-wrap gap-3">
            <Button
              variant="outline"
              disabled={locked}
              onClick={() => store.discardNarrationCandidate()}
            >
              取消候选
            </Button>
            <Button
              disabled={
                disabled ||
                state.dirty ||
                !!state.conflict ||
                state.narrationRecoveryUnavailable
              }
              onClick={() => void onAdopt()}
            >
              {state.narrationPending ? "恢复原采纳" : "采纳为新修订"}
            </Button>
          </div>
        </div>
      ) : (
        <CueList title="当前字幕（成片毫秒）" cues={currentCues} />
      )}
    </div>
  )
}

function CueList({
  title,
  cues,
}: {
  title: string
  cues: StoryboardCaptionCue[]
}) {
  return (
    <div className="space-y-2 text-sm">
      <h3 className="font-medium">{title}</h3>
      {cues.length ? (
        <ol className="max-h-60 space-y-1 overflow-y-auto">
          {cues.map((cue) => (
            <li key={cue.id} className="break-words">
              <span className="mr-2 text-muted-foreground tabular-nums">
                {cue.startMs}–{cue.endMs}
              </span>
              {cue.text}
            </li>
          ))}
        </ol>
      ) : (
        <p className="text-muted-foreground">暂无字幕。</p>
      )}
    </div>
  )
}
