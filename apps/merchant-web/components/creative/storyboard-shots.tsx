"use client"

import { useEffect, useState } from "react"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button, buttonVariants } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { clearProjectActionRecovery } from "../../../../packages/api-client/src/action-recovery"
import { notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { profileAPI } from "../../../../packages/api-client/src/profiles"
import {
  storyboardProduction,
  type StoryboardProductionStatus,
} from "../../../../packages/api-client/src/storyboard-documents"
import { useMerchantSessionScope } from "../auth/merchant-session-context"

const stateLabel: Record<StoryboardProductionStatus["composition"], string> = {
  queued: "已排队",
  ready: "就绪",
  blocked: "等待前置阶段",
  running: "制作中",
  succeeded: "技术完成",
  failed: "失败",
  canceled: "已取消",
  dependency_failed: "前置阶段失败",
  awaiting_evidence: "等待技术核验",
}
const roles = {
  narration: "旁白",
  background_music: "背景音乐",
  sound_effect: "音效",
}

type Props = {
  workspaceId: string
  projectId: string
  taskId: string
  revision: string
}
type ReadState =
  | { kind: "loading" }
  | { kind: "loaded"; value: StoryboardProductionStatus }
  | { kind: "error"; message: string; retry: boolean; signIn: boolean }

export function StoryboardShots(props: Props) {
  const scope = useMerchantSessionScope()
  return (
    <Shots
      key={JSON.stringify([
        scope,
        props.workspaceId,
        props.projectId,
        props.taskId,
        props.revision,
      ])}
      scope={scope}
      {...props}
    />
  )
}

function Shots({
  workspaceId,
  projectId,
  taskId,
  revision,
  scope,
}: Props & { scope: string }) {
  const valid = Boolean(
    scope &&
    /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(taskId) &&
    /^[1-9][0-9]{0,18}$/.test(revision)
  )
  const [read, setRead] = useState<ReadState>({ kind: "loading" })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!valid) return
    const request = new AbortController()
    function deny(error: unknown) {
      try {
        clearProjectActionRecovery(window.sessionStorage, scope, projectId)
      } catch {
        /* Recovery storage fails closed. */
      }
      setRead({
        kind: "error",
        retry: false,
        signIn: error instanceof AuthError && error.code === "UNAUTHENTICATED",
        message: "当前会话无法读取该项目的镜头制作状态。",
      })
      notifyCreativeSessionLoss(error)
    }
    void storyboardProduction
      .status(workspaceId, projectId, taskId, revision, request.signal)
      .then((value) => {
        if (request.signal.aborted) return
        if (value.videoTaskId !== taskId || value.revision !== revision)
          throw new Error("production status scope")
        setRead({ kind: "loaded", value })
      })
      .catch(async (error) => {
        if (request.signal.aborted) return
        const code = error instanceof AuthError ? error.code : ""
        if (code === "UNAUTHENTICATED" || code === "FORBIDDEN") {
          deny(error)
          return
        }
        if (code === "NOT_FOUND") {
          try {
            await profileAPI.project(workspaceId, projectId, request.signal)
            if (!request.signal.aborted)
              setRead({
                kind: "error",
                retry: true,
                signIn: false,
                message:
                  "该分镜修订的制作记录不可访问。请从分镜页核对原制作记录。",
              })
            return
          } catch (access) {
            if (request.signal.aborted) return
            if (
              access instanceof AuthError &&
              ["FORBIDDEN", "NOT_FOUND", "UNAUTHENTICATED"].includes(
                access.code
              )
            ) {
              deny(access)
              return
            }
          }
        }
        if (code === "LICENSE_BLOCKED") {
          setRead({
            kind: "error",
            retry: true,
            signIn: false,
            message: "制作引用的许可待核对，请返回分镜查看许可。",
          })
          return
        }
        setRead({
          kind: "error",
          retry: true,
          signIn: false,
          message: "制作状态暂无法核对，请重试。",
        })
      })
    return () => request.abort()
  }, [attempt, projectId, revision, scope, taskId, valid, workspaceId])

  function refresh() {
    setRead({ kind: "loading" })
    setAttempt((value) => value + 1)
  }

  const projects = `/w/${encodeURIComponent(workspaceId)}/projects`
  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar workspaceId={workspaceId} section="projects" />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="space-y-3">
            <nav
              aria-label="项目返回路径"
              className="flex gap-4 text-sm text-primary underline"
            >
              <a
                href={`${projects}/${encodeURIComponent(projectId)}/storyboard`}
              >
                返回分镜
              </a>
              <a href={projects}>返回项目</a>
            </nav>
            <h1 className="text-3xl font-semibold tracking-tight">镜头制作</h1>
          </div>
          {valid && read.kind === "loaded" && (
            <Button variant="outline" onClick={refresh}>
              刷新制作状态
            </Button>
          )}
        </header>
        {!valid ? (
          <p className="text-sm text-muted-foreground">
            请从分镜页打开一条制作记录。
          </p>
        ) : read.kind === "loading" ? (
          <p role="status">正在读取制作状态…</p>
        ) : read.kind === "error" ? (
          <div role="alert" className="space-y-3 text-sm">
            <p className="text-destructive">{read.message}</p>
            {read.retry && (
              <Button variant="outline" onClick={refresh}>
                重试读取
              </Button>
            )}
            {read.signIn && (
              <a href="/login" className="text-primary underline">
                重新登录
              </a>
            )}
          </div>
        ) : (
          <ProductionDetails
            status={read.value}
            projectPath={`${projects}/${encodeURIComponent(projectId)}`}
          />
        )}
      </main>
    </div>
  )
}

function ProductionDetails({
  status,
  projectPath,
}: {
  status: StoryboardProductionStatus
  projectPath: string
}) {
  return (
    <>
      <section
        aria-labelledby="production-composition"
        className="rounded-2xl border p-5"
      >
        <h2 id="production-composition" className="font-semibold">
          合成 · {stateLabel[status.composition]}
        </h2>
        <p className="mt-2 text-sm text-muted-foreground">
          分镜修订 {status.revision} ·{" "}
          {status.cycle === "0" ? "等待启动制作" : `制作轮次 ${status.cycle}`} ·
          编辑时长 {status.durationMs} 毫秒
        </p>
        <p role="status" className="mt-2 text-sm">
          制作状态 {stateLabel[status.status]}
        </p>
        {status.captionCount !== undefined && (
          <p className="mt-2 text-sm">分镜字幕 {status.captionCount} 段</p>
        )}
        {status.workVersionId && (
          <a
            className={buttonVariants({ variant: "outline", className: "mt-4" })}
            href={`${projectPath}/review?${new URLSearchParams({
              version: status.workVersionId,
              task: status.videoTaskId,
              revision: status.revision,
            })}`}
          >
            查看成片与复核
          </a>
        )}
      </section>
      <section
        aria-labelledby="production-shots"
        className="space-y-3 rounded-2xl border p-5"
      >
        <h2 id="production-shots" className="font-semibold">
          镜头
        </h2>
        <ol className="divide-y">
          {status.shots.map((shot) => (
            <li key={shot.id} className="space-y-1 py-3">
              <div className="flex flex-wrap justify-between gap-2">
                <h3 className="font-medium">{shot.title}</h3>
                <span className="text-sm">{stateLabel[shot.state]}</span>
              </div>
              <p className="text-sm text-muted-foreground">
                成片 {shot.startMs}–{shot.endMs} 毫秒
                {shot.nativeSeconds !== undefined &&
                  ` · 原生请求 ${shot.nativeSeconds} 秒`}
              </p>
              {shot.fileVersionId && (
                <p className="text-sm break-all text-muted-foreground">
                  镜头视频版本 {shot.fileVersionId}
                </p>
              )}
            </li>
          ))}
        </ol>
      </section>
      <section
        aria-labelledby="production-audio"
        className="space-y-3 rounded-2xl border p-5"
      >
        <h2 id="production-audio" className="font-semibold">
          音轨
        </h2>
        {status.audioTracks.length ? (
          <ol className="divide-y">
            {status.audioTracks.map((track, index) => (
              <li key={track.id} className="space-y-1 py-3">
                <div className="flex flex-wrap justify-between gap-2">
                  <h3 className="font-medium">
                    {track.role ? roles[track.role] : `音轨 ${index + 1}`}
                  </h3>
                  <span className="text-sm">
                    {track.state === "included" ? "已纳入合成" : "源音轨就绪"}
                  </span>
                </div>
                <p className="text-sm text-muted-foreground">
                  成片 {track.startMs}–{track.endMs} 毫秒 · 源起点{" "}
                  {track.offsetMs} 毫秒
                  {track.gainMilli !== undefined &&
                    ` · 增益 ${track.gainMilli / 1000}×`}
                </p>
                <p className="text-sm break-all text-muted-foreground">
                  音频版本 {track.fileVersionId}
                </p>
              </li>
            ))}
          </ol>
        ) : (
          <p className="text-sm text-muted-foreground">
            该制作修订没有额外音轨。
          </p>
        )}
      </section>
    </>
  )
}
