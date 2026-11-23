"use client"

import { useState } from "react"
import { useSearchParams } from "next/navigation"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminPaymentOrder, type AdminPaymentReceipt, type AdminRefund } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime } from "./console-kit"

export function PaymentOrdersConsole() {
  const { permissions } = useAdminSession()
  const query = useSearchParams()
  if (!permissions.includes("payment.read")) return <Forbidden permission="payment.read" />
  return <PaymentLookup initialId={query.get("orderId") ?? ""} title="支付订单" label="订单 ID" placeholder="输入支付订单 ID" load={adminConsoleAPI.paymentOrder} render={order => <OrderDetails order={order} permissions={permissions} />} />
}

export function RefundsConsole() {
  const { permissions } = useAdminSession()
  if (!permissions.includes("payment.read")) return <Forbidden permission="payment.read" />
  return <PaymentLookup title="退款处理" label="退款 ID" placeholder="输入退款 ID" load={adminConsoleAPI.refund} render={refund => <RefundDetails refund={refund} permissions={permissions} />} />
}

function PaymentLookup<T>({ initialId = "", title, label, placeholder, load, render }: { initialId?: string; title: string; label: string; placeholder: string; load: (id: string, signal?: AbortSignal) => Promise<T>; render: (value: T) => React.ReactNode }) {
  const [id, setId] = useState(initialId)
  const [value, setValue] = useState<T | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const next = id.trim()
    if (!next || busy) return
    setBusy(true); setError("")
    try { setValue(await load(next)) } catch (reason) { setValue(null); setError(errorMessage(reason)) } finally { setBusy(false) }
  }
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{title}</h1><p className="text-sm text-muted-foreground">按精确标识读取当前领域事实。敏感操作仍由服务端逐项鉴权和幂等校验。</p></header><form onSubmit={submit} className="flex max-w-2xl items-end gap-3"><label className="grid flex-1 gap-2 text-sm">{label}<Input value={id} onChange={event => setId(event.target.value)} placeholder={placeholder} required disabled={busy} /></label><Button type="submit" disabled={busy}>{busy ? "查询中…" : "查询"}</Button></form>{error && <p role="alert" className="text-sm text-destructive">{error}</p>}{value ? render(value) : <Empty>输入标识后查询后台支付事实。</Empty>}</div>
}

function OrderDetails({ order, permissions }: { order: AdminPaymentOrder; permissions: readonly string[] }) {
  const [receipt, setReceipt] = useState<AdminPaymentReceipt | null>(null)
  const [error, setError] = useState("")
  async function reissue() {
    setError("")
    try { setReceipt(await adminConsoleAPI.reissuePayment(order.id)) } catch (reason) { setError(errorMessage(reason)) }
  }
  return <section className="max-w-3xl space-y-4 rounded-xl border p-5"><h2 className="text-lg font-semibold">订单 {order.id}</h2><dl className="grid gap-3 sm:grid-cols-2"><Detail label="空间">{order.workspaceId}</Detail><Detail label="套餐">{order.packageCode}</Detail><Detail label="金额">{order.price.amountMinor} {order.price.currency}</Detail><Detail label="Credits">{order.price.credits}</Detail><Detail label="支付状态">{order.status}</Detail><Detail label="创建时间">{formatTime(order.createdAt)}</Detail></dl>{permissions.includes("payment.reissue") && order.status === "paid" && <Button onClick={() => void reissue()}>按原订单补发到账</Button>}{receipt && <p role="status" className="text-sm">已恢复到账回执 {receipt.providerTrade}，记录于 {formatTime(receipt.recordedAt)}。</p>}{error && <p role="alert" className="text-sm text-destructive">{error}</p>}</section>
}

function RefundDetails({ refund, permissions }: { refund: AdminRefund; permissions: readonly string[] }) {
  const [result, setResult] = useState<AdminRefund | null>(null)
  const [error, setError] = useState("")
  const [providerRefundId, setProviderRefundId] = useState("")
  const [refundedMinor, setRefundedMinor] = useState("")
  async function approve(approved: boolean) {
    setError("")
    try { setResult(await adminConsoleAPI.approveRefund(refund.id, approved)) } catch (reason) { setError(errorMessage(reason)) }
  }
  async function recordResult(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault(); setError("")
    try {
      const next = await adminConsoleAPI.recordRefundResult(refund.id, { providerRefundId: providerRefundId.trim(), refundedMinor: Number(refundedMinor), success: true })
      setResult(next)
    } catch (reason) { setError(errorMessage(reason)) }
  }
  const status = result?.status ?? refund.status
  return <section className="max-w-3xl space-y-4 rounded-xl border p-5"><h2 className="text-lg font-semibold">退款 {refund.id}</h2><dl className="grid gap-3 sm:grid-cols-2"><Detail label="订单">{refund.orderId}</Detail><Detail label="退款金额">{refund.amountMinor}</Detail><Detail label="退款状态">{status}</Detail><Detail label="申请时间">{formatTime(refund.requestedAt)}</Detail></dl>{permissions.includes("refund.approve") && refund.status === "pending" && <div className="flex gap-2"><Button onClick={() => void approve(true)}>批准退款</Button><Button variant="outline" onClick={() => void approve(false)}>拒绝退款</Button></div>}{permissions.includes("refund.process") && (status === "approved" || status === "processing") && <form onSubmit={recordResult} className="space-y-3 rounded-lg bg-muted/50 p-4"><h3 className="font-medium">记录渠道结果</h3><label className="grid gap-2 text-sm">渠道退款号<Input value={providerRefundId} onChange={event => setProviderRefundId(event.target.value)} required /></label><label className="grid gap-2 text-sm">实际退款金额（最小货币单位）<Input value={refundedMinor} onChange={event => setRefundedMinor(event.target.value)} inputMode="numeric" pattern="[1-9][0-9]*" required /></label><Button type="submit">提交渠道结果</Button></form>}{error && <p role="alert" className="text-sm text-destructive">{error}</p>}<p className="text-xs text-muted-foreground">渠道退款结果由具有独立处理权限的后台操作提交，支付状态不会被退款状态覆盖。</p></section>
}
