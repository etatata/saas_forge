"use client"

import { formatCurrency } from "@/lib/format"
import { useState } from "react"
import { useSearchParams } from "next/navigation"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminPaymentOrder, type AdminPaymentReceipt, type AdminRefund } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime, useAdminCopy } from "./console-kit"

export function PaymentOrdersConsole() {
  const { permissions } = useAdminSession()
  const { t } = useAdminCopy()
  const query = useSearchParams()
  if (!permissions.includes("payment.read")) return <Forbidden permission="payment.read" />
  return <PaymentLookup initialId={query.get("orderId") ?? ""} title={t("payments.ordersTitle")} label={t("payments.orderId")} placeholder={t("payments.orderPlaceholder")} load={adminConsoleAPI.paymentOrder} render={order => <OrderDetails order={order} permissions={permissions} />} />
}

export function RefundsConsole() {
  const { permissions } = useAdminSession()
  const { t } = useAdminCopy()
  if (!permissions.includes("payment.read")) return <Forbidden permission="payment.read" />
  return <PaymentLookup title={t("payments.refundsTitle")} label={t("payments.refundId")} placeholder={t("payments.refundPlaceholder")} load={adminConsoleAPI.refund} render={refund => <RefundDetails refund={refund} permissions={permissions} />} />
}

function PaymentLookup<T>({ initialId = "", title, label, placeholder, load, render }: { initialId?: string; title: string; label: string; placeholder: string; load: (id: string, signal?: AbortSignal) => Promise<T>; render: (value: T) => React.ReactNode }) {
  const { locale, t } = useAdminCopy()
  const [id, setId] = useState(initialId)
  const [value, setValue] = useState<T | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const next = id.trim()
    if (!next || busy) return
    setBusy(true); setError("")
    try { setValue(await load(next)) } catch (reason) { setValue(null); setError(errorMessage(reason, locale, t)) } finally { setBusy(false) }
  }
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{title}</h1><p className="text-sm text-muted-foreground">{t("payments.description")}</p></header><form onSubmit={submit} className="flex max-w-2xl items-end gap-3"><label className="grid flex-1 gap-2 text-sm">{label}<Input value={id} onChange={event => setId(event.target.value)} placeholder={placeholder} required disabled={busy} /></label><Button type="submit" disabled={busy}>{busy ? t("payments.querying") : t("payments.query")}</Button></form>{error && <p role="alert" className="text-sm text-destructive">{error}</p>}{value ? render(value) : <Empty>{t("payments.empty")}</Empty>}</div>
}

export function OrderDetails({ order, permissions }: { order: AdminPaymentOrder; permissions: readonly string[] }) {
  const { locale, t } = useAdminCopy()
  const [receipt, setReceipt] = useState<AdminPaymentReceipt | null>(null)
  const [error, setError] = useState("")
  async function reissue() {
    setError("")
    try { setReceipt(await adminConsoleAPI.reissuePayment(order.id)) } catch (reason) { setError(errorMessage(reason, locale, t)) }
  }
  return <section className="max-w-3xl space-y-4 rounded-xl border p-5"><h2 className="text-lg font-semibold">{t("payments.order", { id: order.id })}</h2><dl className="grid gap-3 sm:grid-cols-2"><Detail label={t("payments.workspace")}>{order.workspaceId}</Detail><Detail label={t("payments.package")}>{order.packageCode}</Detail><Detail label={t("payments.amount")}>{formatCurrency(order.price.amountMinor, order.price.currency, locale)}</Detail><Detail label={t("payments.credits")}>{new Intl.NumberFormat(locale).format(order.price.credits)}</Detail><Detail label={t("payments.paymentStatus")}>{t(`payments.status.${order.status}`)}</Detail><Detail label={t("payments.createdAt")}>{formatTime(order.createdAt, locale)}</Detail></dl>{permissions.includes("payment.reissue") && order.status === "paid" && <Button onClick={() => void reissue()}>{t("payments.reissue")}</Button>}{receipt && <p role="status" className="text-sm">{t("payments.receipt", { providerTrade: receipt.providerTrade, date: formatTime(receipt.recordedAt, locale) })}</p>}{error && <p role="alert" className="text-sm text-destructive">{error}</p>}</section>
}

export function RefundDetails({ refund, permissions }: { refund: AdminRefund; permissions: readonly string[] }) {
  const { locale, t } = useAdminCopy()
  const [result, setResult] = useState<AdminRefund | null>(null)
  const [error, setError] = useState("")
  const [providerRefundId, setProviderRefundId] = useState("")
  const [refundedMinor, setRefundedMinor] = useState("")
  async function approve(approved: boolean) {
    setError("")
    try { setResult(await adminConsoleAPI.approveRefund(refund.id, approved)) } catch (reason) { setError(errorMessage(reason, locale, t)) }
  }
  async function recordResult(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault(); setError("")
    try {
      const next = await adminConsoleAPI.recordRefundResult(refund.id, { providerRefundId: providerRefundId.trim(), refundedMinor: Number(refundedMinor), success: true })
      setResult(next)
    } catch (reason) { setError(errorMessage(reason, locale, t)) }
  }
  const status = result?.status ?? refund.status
  return <section className="max-w-3xl space-y-4 rounded-xl border p-5"><h2 className="text-lg font-semibold">{t("payments.refund", { id: refund.id })}</h2><dl className="grid gap-3 sm:grid-cols-2"><Detail label={t("payments.orderId")}>{refund.orderId}</Detail><Detail label={t("payments.amountMinor")}>{new Intl.NumberFormat(locale).format(refund.amountMinor)}</Detail><Detail label={t("payments.refundStatus")}>{t(`payments.status.${status}`)}</Detail><Detail label={t("payments.requestedAt")}>{formatTime(refund.requestedAt, locale)}</Detail></dl>{permissions.includes("refund.approve") && refund.status === "pending" && <div className="flex gap-2"><Button onClick={() => void approve(true)}>{t("payments.approve")}</Button><Button variant="outline" onClick={() => void approve(false)}>{t("payments.reject")}</Button></div>}{permissions.includes("refund.process") && (status === "approved" || status === "processing") && <form onSubmit={recordResult} className="space-y-3 rounded-lg bg-muted/50 p-4"><h3 className="font-medium">{t("payments.recordProviderResult")}</h3><label className="grid gap-2 text-sm">{t("payments.providerRefundId")}<Input value={providerRefundId} onChange={event => setProviderRefundId(event.target.value)} required /></label><label className="grid gap-2 text-sm">{t("payments.refundedAmount")}<Input value={refundedMinor} onChange={event => setRefundedMinor(event.target.value)} inputMode="numeric" pattern="[1-9][0-9]*" required /></label><Button type="submit">{t("payments.submitProviderResult")}</Button></form>}{error && <p role="alert" className="text-sm text-destructive">{error}</p>}<p className="text-xs text-muted-foreground">{t("payments.processingDescription")}</p></section>
}
