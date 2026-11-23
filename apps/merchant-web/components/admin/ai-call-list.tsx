"use client"

import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminAICallPage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Empty, Forbidden, formatTime, LoadState, useConsoleLoad } from "./console-kit"

type Item = AdminAICallPage["items"][number]
const statuses: Record<Item["status"], string> = {
  unknown: "结果未知", accepted: "已受理", succeeded: "成功", rejected: "供应商拒绝", failed: "供应商失败",
}
const permission = "ai_call.read"
const usageUnits: Record<string, string> = {
  input_tokens: "输入 token", output_tokens: "输出 token", images: "张图片", video_seconds: "秒视频", videos: "段视频",
}

export function AICallsPage({ filters }: { filters: string }) {
  const { permissions } = useAdminSession()
  const allowed = permissions.includes(permission)
  const query = new URLSearchParams(filters)
  const page = useConsoleLoad(allowed ? signal => adminConsoleAPI.aiCalls(query, signal) : null, filters)
  if (!allowed) return <Forbidden permission={permission} />

  const fromDate = query.get("fromDate") ?? ""
  const beforeDate = query.get("beforeDate") ?? ""
  const timeZone = query.get("timeZone") ?? "UTC"
  const first = new URLSearchParams(query)
  first.delete("cursor")
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold">AI 调用</h1>
    <form action="/admin/ai-calls" className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1 text-sm">登记起始日期<Input type="date" name="fromDate" defaultValue={fromDate} required /></label>
      <label className="grid gap-1 text-sm">登记截止日期（不含）<Input type="date" name="beforeDate" defaultValue={beforeDate} min={fromDate} required /></label>
      <label className="grid gap-1 text-sm">时区<Input name="timeZone" defaultValue={timeZone} required maxLength={100} /></label>
      <label className="grid gap-1 text-sm">空间 ID<Input name="workspaceId" defaultValue={query.get("workspaceId") ?? ""} maxLength={36} /></label>
      <label className="grid gap-1 text-sm">AI 作业 ID<Input name="jobId" defaultValue={query.get("jobId") ?? ""} maxLength={36} /></label>
      {permissions.includes("cost.read") && <label className="grid gap-1 text-sm">费用查看用途
        <select name="costPurpose" defaultValue={query.get("costPurpose") ?? ""} className="h-9 rounded-md border bg-background px-2">
          <option value="">隐藏费用</option>
          <option value="operations_review">运营核查</option>
          <option value="billing_review">账务核查</option>
        </select>
      </label>}
      <Button type="submit" variant="outline">查询</Button>
    </form>
    <LoadState state={page.state} permission={permission} onRetry={page.reload}>{data => <>
      {data.items.length === 0 ? <Empty>该范围暂无已提交的 AI 调用。</Empty> :
        <div className="overflow-x-auto rounded-xl border">
          <table className="w-full min-w-[64rem] text-left text-sm">
            <thead className="border-b bg-muted/40 text-muted-foreground"><tr>
              {["AI 作业与尝试", "供应商与模型", "账号与配置", "外部编号", "传输时间", "状态", "用量", "费用"].map(label =>
                <th key={label} scope="col" className="px-4 py-3 font-medium">{label}</th>
              )}
            </tr></thead>
            <tbody>{data.items.map(item => {
              const context = new URLSearchParams(query)
              context.set("callWorkspaceId", item.workspaceId)
              context.set("returnCallList", "1")
              return <tr key={item.id} className="border-b align-top last:border-0">
                <td className="px-4 py-3">
                  <Link className="font-medium text-primary underline" href={`/admin/ai-calls/${encodeURIComponent(item.id)}?${context}`}>查看尝试 {item.number}</Link>
                  <span className="mt-1 block break-all text-xs text-muted-foreground">{item.jobId}</span>
                </td>
                <td className="px-4 py-3">{item.provider} · {item.model}<span className="mt-1 block text-xs text-muted-foreground">{item.capability}</span></td>
                <td className="px-4 py-3">{item.accountRef}<span className="mt-1 block break-all text-xs text-muted-foreground">{item.routeVersionId}</span></td>
                <td className="break-all px-4 py-3">{item.externalId || "缺少记录"}</td>
                <td className="space-y-1 px-4 py-3 text-xs">
                  <div>提交 {formatTime(item.submittedAt)}</div>
                  <div>首响 {formatTime(item.firstResponseAt)}</div>
                  <div>终态 {formatTime(item.finishedAt)}</div>
                </td>
                <td className="px-4 py-3">{statuses[item.status]}
                  {item.errorHttpStatus && <span className="block text-xs">HTTP {item.errorHttpStatus}</span>}
                  {item.errorProviderState && <span className="block text-xs">{item.errorProviderState}</span>}
                </td>
                <td className="px-4 py-3">{item.usage ? Object.entries(item.usage).map(([unit, quantity]) =>
                  <span key={unit} className="block whitespace-nowrap">{quantity} {usageUnits[unit]}</span>
                ) : "未知"}</td>
                <td className="space-y-1 px-4 py-3">{permissions.includes("cost.read") ? (item.costs ? <>
                  {item.costs.originalExpenses.length ? item.costs.originalExpenses.map(total => <div key={total.currency}>
                    {total.knownActual !== null ? `${total.knownActual} ${total.currency}` :
                      total.estimated !== null ? `估算 ${total.estimated} ${total.currency}` : "实际未知"}
                    {total.reconciled !== null ? " · 含已对账" : total.reported !== null ? " · 供应商报告" : ""}
                    {total.knownActual !== null && total.unknownCount > 0 ? " · 含未知费用" : ""}
                  </div>) : <span>无费用记录</span>}
                  <span className="block break-all text-xs text-muted-foreground">账务单元 {item.costs.billingUnitId}</span>
                </> : "选择用途后查看") : "未授权"}</td>
              </tr>
            })}</tbody>
          </table>
        </div>}
      {(query.has("cursor") || data.nextCursor) && <nav aria-label="调用列表分页" className="flex gap-4 text-sm">
        {query.has("cursor") && <Link className="text-primary underline" href={`/admin/ai-calls?${first}`}>返回第一页</Link>}
        {data.nextCursor && <Link className="text-primary underline" href={`/admin/ai-calls?${new URLSearchParams([...first, ["cursor", data.nextCursor]])}`}>下一页</Link>}
      </nav>}
    </>}</LoadState>
  </div>
}
