"use client"

import { useEffect, useRef, useState } from "react"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { listUserAIRuns, listUserCatalogSkills, readUserCredits, getUserSubscription, type UserSubscription } from "../../../../packages/api-client/src/user-console"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { UserSidebar } from "@/components/user-sidebar"
import { Button } from "@/components/ui/button"
import { useTranslations } from "next-intl"

type Section = "ai" | "credits" | "billing"
type LoadState<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "empty" } | { kind: "loaded"; value: T }

function errorMessage(error: unknown, translate: (key: string) => string) {
  if (error instanceof AuthError && error.code === "NOT_FOUND") return translate("notFound")
  return translate("loadFailed")
}

function formatCredits(value: string, locale: string) {
  try { return new Intl.NumberFormat(locale).format(BigInt(value)) } catch { return value }
}

export function SubscriptionSummary({ workspaceId }: { workspaceId: string }) {
  const t = useTranslations("billing")
  const scope = useUserSessionScope()
  const [state, setState] = useState<LoadState<UserSubscription>>({ kind: "loading" })
  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    void getUserSubscription(workspaceId, controller.signal).then(value => {
      if (!controller.signal.aborted) setState(value?.id ? { kind: "loaded", value } : { kind: "empty" })
    }).catch(error => {
      if (!controller.signal.aborted) setState(error instanceof AuthError && error.code === "NOT_FOUND" ? { kind: "empty" } : { kind: "error", message: t("loadFailed") })
    })
    return () => controller.abort()
  }, [scope, t, workspaceId])
  return <section className="space-y-3 rounded-xl border bg-card p-5" aria-labelledby="subscription-summary"><h2 id="subscription-summary" className="text-lg font-semibold">{t("subscription")}</h2>{state.kind === "loading" && <p role="status" aria-busy="true" className="text-sm text-muted-foreground">{t("loading")}</p>}{state.kind === "error" && <p role="alert" className="rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-sm text-destructive">{state.message}</p>}{state.kind === "empty" && <p className="text-sm text-muted-foreground">{t("noSubscription")}</p>}{state.kind === "loaded" && <dl className="grid gap-3 sm:grid-cols-3"><div><dt className="text-sm text-muted-foreground">{t("plan")}</dt><dd className="font-medium">{state.value.planKey}</dd></div><div><dt className="text-sm text-muted-foreground">{t("status")}</dt><dd className="font-medium">{state.value.status}</dd></div><div><dt className="text-sm text-muted-foreground">{t("periodEnd")}</dt><dd className="font-medium">{state.value.periodEnd ? new Date(state.value.periodEnd).toLocaleDateString("zh-CN") : "—"}</dd></div></dl>}</section>
}

function useWorkspacePage<T extends { items: unknown[] }>(
  workspaceId: string,
  readPage: (workspaceId: string, cursor: string, signal: AbortSignal) => Promise<T>,
  showEmptySummary = false,
) {
  const t = useTranslations("errors")
  const scope = useUserSessionScope()
  const [query, setQuery] = useState({ scope, workspaceId, cursor: "", revision: 0 })
  const [result, setResult] = useState<{ key: string; state: LoadState<T> }>()
  const queryKey = `${query.scope}|${query.workspaceId}|${query.cursor}|${query.revision}`
  const latestQueryKey = useRef(queryKey)
  latestQueryKey.current = queryKey

  useEffect(() => {
    if (query.scope === scope && query.workspaceId === workspaceId) return
    setQuery({ scope, workspaceId, cursor: "", revision: query.revision + 1 })
  }, [query.revision, query.scope, query.workspaceId, scope, workspaceId])

  useEffect(() => {
    if (!query.scope || query.scope !== scope || query.workspaceId !== workspaceId) return
    const controller = new AbortController()
    void readPage(query.workspaceId, query.cursor, controller.signal).then(value => {
      if (controller.signal.aborted || latestQueryKey.current !== queryKey) return
      const state: LoadState<T> = showEmptySummary || value.items.length ? { kind: "loaded", value } : { kind: "empty" }
      setResult({ key: queryKey, state })
    }).catch(error => {
      if (!controller.signal.aborted && latestQueryKey.current === queryKey) setResult({ key: queryKey, state: { kind: "error", message: errorMessage(error, t) } })
    })
    return () => controller.abort()
  }, [query, queryKey, readPage, scope, showEmptySummary, t, workspaceId])

  const state: LoadState<T> = result?.key === queryKey ? result.state : { kind: "loading" }
  const load = (cursor: string) => setQuery(current => ({ scope, workspaceId, cursor, revision: current.revision + 1 }))
  return { state, load }
}

export function WorkspaceCreditsConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const t = useTranslations("userConsole")
  const { state, load } = useWorkspacePage(workspaceId, readUserCredits, true)
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="credits" title={t("creditsTitle")}><div className="space-y-5">{state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">{t("loadingCredits")}</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => load("")} />}{state.kind === "loaded" && <><dl className="grid gap-3 sm:grid-cols-3"><Metric label={t("availableBalance")} value={`${formatCredits(state.value.wallet.available, locale)} Credits`} /><Metric label={t("reservedBalance")} value={`${formatCredits(state.value.wallet.reserved, locale)} Credits`} /><Metric label={t("taskCount")} value={String(state.value.summary.taskCount)} /></dl><section className="rounded-xl border bg-card p-5"><h2 className="font-semibold">{t("creditLedger")}</h2>{state.value.items.length === 0 ? <p className="mt-3 text-sm text-muted-foreground">{t("emptyCredits")}</p> : <ul className="mt-3 divide-y text-sm">{state.value.items.map(item => <li className="flex justify-between gap-3 py-3" key={item.id}><span>{item.kind}</span><span className="tabular-nums">{formatCredits(item.amount, locale)}</span></li>)}</ul>}{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => load(state.value.nextCursor ?? "")}>{t("nextPage")}</Button>}</section></>}</div></ConsoleShell>
}

export function WorkspaceCatalogConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const t = useTranslations("userConsole")
  const { state, load } = useWorkspacePage(workspaceId, listUserCatalogSkills)
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="ai" title={t("catalogTitle")}><div>{state.kind === "loading" && <p role="status" aria-busy="true" className="text-sm text-muted-foreground">{t("loadingCatalog")}</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => load("")} />}{state.kind === "empty" && <p className="rounded-xl border bg-card p-5 text-sm text-muted-foreground">{t("emptyCatalog")}</p>}{state.kind === "loaded" && <><div className="grid min-w-0 gap-3 sm:grid-cols-2">{state.value.items.map(skill => <article className="min-w-0 rounded-xl border bg-card p-5 transition-colors hover:border-ring/60 hover:bg-accent/40 focus-within:ring-3 focus-within:ring-ring/50" key={skill.skillId}><h2 className="break-words font-medium">{skill.code}</h2><p className="mt-2 break-words text-sm text-muted-foreground">{t("version", { version: skill.version })} · {skill.workflow}</p><p className="mt-2 break-words text-sm">{t("capabilities")}: {skill.capabilities.join("、") || "—"}</p></article>)}</div>{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => load(state.value.nextCursor ?? "")}>{t("nextPage")}</Button>}</>}</div></ConsoleShell>
}

export function WorkspaceAIRunsConsole({ locale, workspaceId }: { locale: string; workspaceId: string }) {
  const t = useTranslations("userConsole")
  const { state, load } = useWorkspacePage(workspaceId, listUserAIRuns)
  return <ConsoleShell locale={locale} workspaceId={workspaceId} section="ai" title={t("runsTitle")}><div>{state.kind === "loading" && <p role="status" aria-busy="true" className="text-sm text-muted-foreground">{t("loadingRuns")}</p>}{state.kind === "error" && <Retry message={state.message} onRetry={() => load("")} />}{state.kind === "empty" && <p className="rounded-xl border bg-card p-5 text-sm text-muted-foreground">{t("emptyRuns")}</p>}{state.kind === "loaded" && <><div className="min-w-0 overflow-x-auto rounded-xl border bg-card"><table className="w-full min-w-[38rem] text-left text-sm"><thead className="bg-muted"><tr><th className="whitespace-nowrap px-4 py-3">{t("run")}</th><th className="whitespace-nowrap px-4 py-3">{t("status")}</th><th className="whitespace-nowrap px-4 py-3">{t("provider")}</th><th className="whitespace-nowrap px-4 py-3">Credits</th></tr></thead><tbody>{state.value.items.map(run => <tr className="border-t" key={run.id}><td className="max-w-[18rem] break-all px-4 py-3 font-mono text-xs">{run.id}</td><td className="max-w-[12rem] break-words px-4 py-3">{run.status}</td><td className="max-w-[12rem] break-words px-4 py-3">{run.provider || "—"}</td><td className="whitespace-nowrap px-4 py-3">{run.credits || "—"}</td></tr>)}</tbody></table></div>{state.value.nextCursor && <Button className="mt-4" variant="outline" onClick={() => load(state.value.nextCursor ?? "")}>{t("nextPage")}</Button>}</>}</div></ConsoleShell>
}

function ConsoleShell({ locale, workspaceId, section, title, children }: { locale: string; workspaceId: string; section: Section; title: string; children: React.ReactNode }) { return <div className="min-h-svh min-w-0 overflow-x-clip bg-background text-foreground md:grid md:grid-cols-[220px_minmax(0,1fr)]"><UserSidebar locale={locale} workspaceId={workspaceId} section={section} /><main className="min-w-0 space-y-6 p-4 sm:p-6 lg:p-10"><h1 className="break-words text-3xl font-semibold tracking-tight">{title}</h1>{children}</main></div> }
function Retry({ message, onRetry }: { message: string; onRetry: () => void }) { const t = useTranslations("common"); return <div role="alert" className="space-y-3 rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-sm text-destructive"><p className="break-words">{message}</p><Button variant="outline" onClick={onRetry}>{t("retry")}</Button></div> }
function Metric({ label, value }: { label: string; value: string }) { return <div className="rounded-xl border bg-card p-4"><dt className="text-sm text-muted-foreground">{label}</dt><dd className="mt-1 text-2xl font-semibold tabular-nums">{value}</dd></div> }
