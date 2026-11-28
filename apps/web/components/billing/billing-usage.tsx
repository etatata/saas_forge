"use client"

import { useEffect, useState, type FormEvent } from "react"
import { Coins, Layers, SquareCheck } from "lucide-react"
import { useMerchantSessionScope } from "@/components/auth/merchant-session-context"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { readMerchantCreditUsage, type MerchantCreditUsage } from "../../../../packages/api-client/src/billing-usage"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { userAppPath } from "@/lib/user-surface"
import { SubscriptionSummary } from "@/components/user-console/user-console"

const kindLabels: Record<MerchantCreditUsage["items"][number]["kind"], string> = {
  grant: "额度到账",
  adjustment_debit: "额度调减",
  generation_reserve: "生成预占",
  generation_release: "生成预占释放",
  generation_settle: "生成已扣除",
  generation_refund: "消耗退回",
  refund_reserve: "退款额度冻结",
  refund_release: "退款额度解冻",
  refund_commit: "退款额度回收",
}

function credits(value: string) {
  return new Intl.NumberFormat("zh-CN").format(BigInt(value))
}

type Query = { fromDate: string; beforeDate: string; cursor: string; revision: number }
type State = { kind: "loading" } | { kind: "denied" } | { kind: "failed" } | { kind: "loaded"; report: MerchantCreditUsage }
const month: Query = { fromDate: "", beforeDate: "", cursor: "", revision: 0 }

export function BillingUsagePage({ workspaceId, locale }: { workspaceId: string; locale?: string }) {
  const merchantScope = useMerchantSessionScope()
  const userScope = useUserSessionScope()
  const scope = locale ? userScope : merchantScope
  return <BillingUsageContent key={JSON.stringify([scope, workspaceId, locale])} scope={scope} workspaceId={workspaceId} locale={locale} />
}

function BillingUsageContent({ scope, workspaceId, locale }: { scope: string; workspaceId: string; locale?: string }) {
  const [query, setQuery] = useState(month)
  const [state, setState] = useState<State>({ kind: "loading" })
  const [dates, setDates] = useState({ fromDate: "", beforeDate: "" })

  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    const params = new URLSearchParams()
    if (query.fromDate) params.set("fromDate", query.fromDate)
    if (query.beforeDate) params.set("beforeDate", query.beforeDate)
    if (query.cursor) params.set("cursor", query.cursor)
    void readMerchantCreditUsage(workspaceId, params, controller.signal).then(report => {
      if (!controller.signal.aborted) setState({ kind: "loaded", report })
    }).catch(error => {
      if (controller.signal.aborted) return
      setState({ kind: creativeAccessLost(error) ? "denied" : "failed" })
      notifyCreativeSessionLoss(error)
    })
    return () => controller.abort()
  }, [query, scope, workspaceId])

  function load(next: Omit<Query, "revision">) {
    setState({ kind: "loading" })
    setQuery(current => ({ ...next, revision: current.revision + 1 }))
  }

  function applyDates(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    load({ ...dates, cursor: "" })
  }

  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar locale={locale} workspaceId={workspaceId} section="billing" />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <h1 className="text-3xl font-semibold tracking-tight">用量与计费</h1>
        {locale && <SubscriptionSummary workspaceId={workspaceId} />}
        {state.kind !== "denied" && (
          <form className="flex flex-wrap items-end gap-3" onSubmit={applyDates}>
            <label className="grid gap-1 text-sm">起始日期<Input type="date" required value={dates.fromDate} onChange={event => setDates({ ...dates, fromDate: event.target.value })} /></label>
            <label className="grid gap-1 text-sm">截止日期（不含）<Input type="date" required value={dates.beforeDate} onChange={event => setDates({ ...dates, beforeDate: event.target.value })} /></label>
            <Button type="submit" variant="outline">筛选</Button>
            <Button type="button" variant="ghost" onClick={() => { setDates({ fromDate: "", beforeDate: "" }); load(month) }}>本月</Button>
          </form>
        )}
        {state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">正在读取用量…</p>}
        {state.kind === "denied" && <p role="alert" className="text-sm text-destructive">当前会话无法读取此空间的用量。<a href={locale ? userAppPath(locale) : "/spaces"} className="ml-2 underline">返回工作空间</a></p>}
        {state.kind === "failed" && (
          <div role="alert" className="space-y-2 text-sm text-destructive">
            <p>暂时无法读取用量。请检查起始日期与截止日期后再试。</p>
            <Button variant="outline" onClick={() => load(query)}>重试</Button>
          </div>
        )}
        {state.kind === "loaded" && <UsageReport report={state.report} query={query} load={load} />}
      </main>
    </div>
  )
}

function UsageReport({ report, query, load }: { report: MerchantCreditUsage; query: Query; load: (next: Omit<Query, "revision">) => void }) {
  const dateTime = new Intl.DateTimeFormat("zh-CN", { timeZone: report.timeZone, dateStyle: "medium", timeStyle: "short" })
  const totals = [
    { label: "可用余额", value: `${credits(report.wallet.available)} Credits`, icon: Coins },
    { label: "期间净消耗", value: `${credits(report.summary.net)} Credits`, icon: Layers },
    { label: "已结算任务数", value: report.summary.taskCount, icon: SquareCheck },
  ]
  const period = { fromDate: report.fromDate, beforeDate: report.beforeDate }
  return (
    <>
      <p className="text-sm text-muted-foreground">{report.fromDate} 至 {report.beforeDate}（不含） · {report.timeZone}</p>
      <dl className="grid gap-3 sm:grid-cols-3">
        {totals.map(({ label, value, icon: Icon }) => (
          <div key={label} className="grid grid-cols-[auto_1fr] gap-x-3 rounded-xl border bg-card p-4">
            <Icon className="row-span-2 mt-0.5 size-5 text-primary" aria-hidden="true" />
            <dt className="text-sm text-muted-foreground">{label}</dt>
            <dd className="text-2xl font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
        <span>生成预占 {credits(report.wallet.reserved)}</span>
        <span>退款额度冻结 {credits(report.wallet.refundReserved)}</span>
        <span>期间扣除 {credits(report.summary.settled)}</span>
        <span>期间退回 {credits(report.summary.returned)}</span>
      </p>
      <section className="space-y-4 rounded-xl border bg-card p-4" aria-labelledby="usage-postings">
        <h2 id="usage-postings" className="text-lg font-semibold">用量记录</h2>
        {report.items.length === 0 ? <p className="text-sm text-muted-foreground">此期间暂无流水。</p> : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="bg-muted text-muted-foreground"><tr>
                <th scope="col" className="px-3 py-2">入账时间</th>
                <th scope="col" className="px-3 py-2">类型</th>
                <th scope="col" className="px-3 py-2 text-right">Credits</th>
                <th scope="col" className="px-3 py-2">流水</th>
              </tr></thead>
              <tbody>{report.items.map(entry => (
                <tr key={entry.id} className="border-t">
                  <td className="whitespace-nowrap px-3 py-2"><time dateTime={entry.postedAt}>{dateTime.format(new Date(entry.postedAt))}</time></td>
                  <td className="min-w-28 px-3 py-2">{kindLabels[entry.kind]}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{credits(entry.amount)}</td>
                  <td className="px-3 py-2">
                    <details><summary className="cursor-pointer text-primary">流水编号</summary>
                      <p className="break-all">{entry.id}</p>
                      {entry.originalEntryId && entry.originalPostedAt && entry.originalAmount && (
                        <div className="mt-1 space-y-1">
                          <p>原扣除 {credits(entry.originalAmount)} Credits · <time dateTime={entry.originalPostedAt}>{dateTime.format(new Date(entry.originalPostedAt))}</time></p>
                          <p className="break-all">{entry.originalEntryId}</p>
                        </div>
                      )}
                    </details>
                  </td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-2">
          {query.cursor && <Button variant="outline" onClick={() => load({ ...period, cursor: "" })}>返回第一页</Button>}
          {report.nextCursor && <Button variant="outline" onClick={() => load({ ...period, cursor: report.nextCursor ?? "" })}>下一页</Button>}
        </div>
      </section>
    </>
  )
}
