"use client"

import { useEffect, useState } from "react"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { listUserAIRuns, listUserCatalogSkills, readUserCredits, getUserSubscription, type UserAIRunPage, type UserCatalogSkillPage, type UserCreditUsage, type UserSubscription } from "../../../../packages/api-client/src/user-console"
import { workspaceAPI, type WorkspacePage } from "../../../../packages/api-client/src/workspaces"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button } from "@/components/ui/button"
import { userWorkspacePath } from "@/lib/user-surface"

type Section = "ai" | "credits" | "billing"
type LoadState<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "empty" } | { kind: "loaded"; value: T }

function errorMessage(error: unknown) {
  if (error instanceof AuthError && error.code === "NOT_FOUND") return "此空间暂无记录。"
  return "暂时无法读取数据，请稍后重试。"
}

function formatCredits(value: string) {
  try { return new Intl.NumberFormat("zh-CN").format(BigInt(value)) } catch { return value }
}

export function WorkspaceConsoleEntry({ locale, section, title, description, target }: { locale: string; section: Section; title: string; description: string; target: string }) {
  const scope = useUserSessionScope()
  const [state, setState] = useState<LoadState<WorkspacePage>>({ kind: "loading" })
  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void workspaceAPI.list(null, controller.signal).then(page => {
      if (!controller.signal.aborted) setState(page.items.length ? { kind: "loaded", value: page } : { kind: "empty" })
    }).catch(error => {
      if (!controller.signal.aborted) setState({ kind: "error", message: errorMessage(error) })
    })
    return () => controller.abort()
  }, [scope])
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <MerchantSidebar locale={locale} section={section} />
    <main className="min-w-0 space-y-6 p-6 lg:p-10">
      <div><h1 className="text-3xl font-semibold tracking-tight">{title}</h1><p className="mt-2 text-sm text-muted-foreground">{description}</p></div>
      {state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取工作空间…</p>}
      {state.kind === "error" && <p role="alert" className="text-sm text-destructive">{state.message}</p>}
      {state.kind === "empty" && <p className="rounded-xl border p-5 text-sm text-muted-foreground">暂无可访问的工作空间。</p>}
      {state.kind === "loaded" && <div className="grid gap-3 sm:grid-cols-2">{state.value.items.map(workspace => <a className="rounded-xl border p-5 transition hover:border-primary" key={workspace.id} href={userWorkspacePath(locale, workspace.id, target)}><h2 className="font-medium">{workspace.name}</h2><p className="mt-1 text-sm text-muted-foreground">{workspace.role} · {workspace.memberCount} 位成员</p></a>)}</div>}
    </main>
  </div>
}

export function SubscriptionSummary({ workspaceId }: { workspaceId: string }) {
  const scope = useUserSessionScope()
  const [state, setState] = useState<LoadState<UserSubscription>>({ kind: "loading" })
  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void getUserSubscription(workspaceId, controller.signal).then(value => {
      if (!controller.signal.aborted) setState(value?.id ? { kind: "loaded", value } : { kind: "empty" })
    }).catch(error => {
      if (!controller.signal.aborted) setState(error instanceof AuthError && error.code === "NOT_FOUND" ? { kind: "empty" } : { kind: "error", message: errorMessage(error) })
    })
    return () => controller.abort()
  }, [scope, workspaceId])
  return <section className="space-y-3 rounded-xl border bg-card p-5" aria-labelledby="subscription-summary"><h2 id="subscription-summary" className="text-lg font-semibold">当前订阅</h2>{state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取订阅…</p>}{state.kind === "error" && <p role="alert" className="text-sm text-destructive">{state.message}</p>}{state.kind === "empty" && <p className="text-sm text-muted-foreground">当前空间暂无有效订阅。</p>}{state.kind === "loaded" && <dl className="grid gap-3 sm:grid-cols-3"><div><dt className="text-sm text-muted-foreground">计划</dt><dd className="font-medium">{state.value.planKey}</dd></div><div><dt className="text-sm text-muted-foreground">状态</dt><dd className="font-medium">{state.value.status}</dd></div><div><dt className="text-sm text-muted-foreground">周期结束</dt><dd className="font-medium">{state.value.periodEnd ? new Date(state.value.periodEnd).toLocaleDateString("zh-CN") : "—"}</dd></div></dl>}</section>
}

export function WorkspaceCreditsConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const scope = useUserSessionScope()
  const [cursor, setCursor] = useState("")
  const [state, setState] = useState<LoadState<UserCreditUsage>>({ kind: "loading" })
  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    setState({ kind: "loading" })
    void readUserCredits(workspaceId, cursor, controller.signal).then(value => {
      if (!controller.signal.aborted) setState(value.items?.length ? { kind: "loaded", value } : { kind: "loaded", value })
    }).catch(error => { if (!controller.signal.aborted) setState({ kind: "error", message: errorMessage(error) }) })
    return () => controller.abort()
  }, [cursor, scope, workspaceId])
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="credits" title="Credits"><div className="space-y-5">{state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取 Credits…</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => setCursor("")} />}{state.kind === "loaded" && <><dl className="grid gap-3 sm:grid-cols-3"><Metric label="可用余额" value={`${formatCredits(state.value.wallet.available)} Credits`} /><Metric label="预占中" value={`${formatCredits(state.value.wallet.reserved)} Credits`} /><Metric label="任务数" value={String(state.value.summary.taskCount)} /></dl><section className="rounded-xl border bg-card p-5"><h2 className="font-semibold">Credits 流水</h2>{state.value.items.length === 0 ? <p className="mt-3 text-sm text-muted-foreground">暂无 Credits 流水。</p> : <ul className="mt-3 divide-y text-sm">{state.value.items.map(item => <li className="flex justify-between gap-3 py-3" key={item.id}><span>{item.kind}</span><span className="tabular-nums">{formatCredits(item.amount)}</span></li>)}</ul>}{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => setCursor(state.value.nextCursor ?? "")}>下一页</Button>}</section></>}</div></ConsoleShell>
}

export function WorkspaceCatalogConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const scope = useUserSessionScope()
  const [cursor, setCursor] = useState("")
  const [state, setState] = useState<LoadState<UserCatalogSkillPage>>({ kind: "loading" })
  useEffect(() => { if (!scope) return; const controller = new AbortController(); setState({ kind: "loading" }); void listUserCatalogSkills(workspaceId, cursor, controller.signal).then(value => { if (!controller.signal.aborted) setState(value.items?.length ? { kind: "loaded", value } : { kind: "empty" }) }).catch(error => { if (!controller.signal.aborted) setState({ kind: "error", message: errorMessage(error) }) }); return () => controller.abort() }, [cursor, scope, workspaceId])
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="ai" title="AI 能力目录"><div>{state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取目录…</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => setCursor("")} />}{state.kind === "empty" && <p className="rounded-xl border p-5 text-sm text-muted-foreground">暂无已发布的 AI 能力。</p>}{state.kind === "loaded" && <><div className="grid gap-3 sm:grid-cols-2">{state.value.items.map(skill => <article className="rounded-xl border bg-card p-5" key={skill.skillId}><h2 className="font-medium">{skill.code}</h2><p className="mt-2 text-sm text-muted-foreground">版本 v{skill.version} · {skill.workflow}</p><p className="mt-2 text-sm">能力：{skill.capabilities.join("、") || "—"}</p></article>)}</div>{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => setCursor(state.value.nextCursor ?? "")}>下一页</Button>}</>}</div></ConsoleShell>
}

export function WorkspaceAIRunsConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const scope = useUserSessionScope()
  const [cursor, setCursor] = useState("")
  const [state, setState] = useState<LoadState<UserAIRunPage>>({ kind: "loading" })
  useEffect(() => { if (!scope) return; const controller = new AbortController(); setState({ kind: "loading" }); void listUserAIRuns(workspaceId, cursor, controller.signal).then(value => { if (!controller.signal.aborted) setState(value.items?.length ? { kind: "loaded", value } : { kind: "empty" }) }).catch(error => { if (!controller.signal.aborted) setState({ kind: "error", message: errorMessage(error) }) }); return () => controller.abort() }, [cursor, scope, workspaceId])
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="ai" title="AI 运行"><div>{state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取运行记录…</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => setCursor("")} />}{state.kind === "empty" && <p className="rounded-xl border p-5 text-sm text-muted-foreground">暂无 AI 运行记录。</p>}{state.kind === "loaded" && <><div className="overflow-x-auto rounded-xl border bg-card"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="px-4 py-3">运行</th><th className="px-4 py-3">状态</th><th className="px-4 py-3">供应商</th><th className="px-4 py-3">Credits</th></tr></thead><tbody>{state.value.items.map(run => <tr className="border-t" key={run.id}><td className="px-4 py-3 font-mono text-xs">{run.id}</td><td className="px-4 py-3">{run.status}</td><td className="px-4 py-3">{run.provider || "—"}</td><td className="px-4 py-3">{run.credits || "—"}</td></tr>)}</tbody></table></div>{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => setCursor(state.value.nextCursor ?? "")}>下一页</Button>}</>}</div></ConsoleShell>
}

function ConsoleShell({ locale, workspaceId, section, title, children }: { locale: string; workspaceId: string; section: Section; title: string; children: React.ReactNode }) { return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]"><MerchantSidebar locale={locale} workspaceId={workspaceId} section={section} /><main className="min-w-0 space-y-6 p-6 lg:p-10"><h1 className="text-3xl font-semibold tracking-tight">{title}</h1>{children}</main></div> }
function Retry({ message, onRetry }: { message: string; onRetry: () => void }) { return <div role="alert" className="space-y-3 text-sm text-destructive"><p>{message}</p><Button variant="outline" onClick={onRetry}>重试</Button></div> }
function Metric({ label, value }: { label: string; value: string }) { return <div className="rounded-xl border bg-card p-4"><dt className="text-sm text-muted-foreground">{label}</dt><dd className="mt-1 text-2xl font-semibold tabular-nums">{value}</dd></div> }
