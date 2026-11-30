import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import "./admin-render-hooks.ts"

const { AdminLocaleContext, createAdminLocaleValue } = await import("../components/admin/admin-locale-provider.tsx")
const { ExpenseDetail, ExpenseTotals } = await import("../components/admin/ai-call-costs.tsx")

const entry = {
  id: "event", workspaceId: "workspace", sequence: "2", kind: "generation_reserve" as const,
  businessKey: "request", transactionGroupId: "transaction", billingUnitId: "unit",
  reservationId: "reservation", grantLotId: "lot", amount: "9007199254740993",
  availableDelta: "-9007199254740993", reservedDelta: "9007199254740993", refundReservedDelta: "0",
  allocations: [{ allocationId: "allocation", reservationId: "reservation", grantLotId: "lot", amount: "9007199254740993" }],
}

for (const [locale, labels] of [
  ["en-US", ["Entry type", "Available balance change", "Reserved balance change", "Refund hold change", "Transaction group", "Allocation"]],
  ["zh-CN", ["流水类型", "可用额度变动", "预占额度变动", "退款冻结额度变动", "交易组", "分配记录"]],
] as const) {
  test(`ledger details and totals identify balance movements in ${locale} without losing precision`, () => {
    const html = renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) },
      createElement(ExpenseTotals, { totals: [entry] }), createElement(ExpenseDetail, { expense: entry })))
    for (const label of labels) assert.ok(html.includes(label), label)
    assert.ok(html.includes("-9,007,199,254,740,993"))
  })
}

test("operations links and form actions retain their locale before the first request", () => {
  for (const name of ["ai-call-list", "ai-call-detail", "model-costs", "credit-adjustments-console", "tickets-console"]) {
    const source = readFileSync(new URL(`../components/admin/${name}.tsx`, import.meta.url), "utf8")
    assert.doesNotMatch(source, /["`]\/admin(?:\/|["`])/, name)
  }
})

test("order and refund details display the contract unit and localized status", async () => {
  const payments = await import("../components/admin/payment-console.tsx")
  const order = {
    id: "order", accountId: "account", workspaceId: "workspace", packageCode: "package",
    price: { amountMinor: 1299, currency: "USD" as const, version: 1, credits: 2000, validUntil: "2026-01-02T00:00:00Z" },
    status: "paid" as const, createdAt: "2026-01-01T00:00:00Z",
  }
  const refund = { id: "refund", orderId: "order", status: "partial" as const, amountMinor: 299, requestedAt: order.createdAt }
  for (const locale of ["en-US", "zh-CN"]) {
    const html = renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) },
      createElement(payments.OrderDetails, { order, permissions: [] }), createElement(payments.RefundDetails, { refund, permissions: [] })))
    for (const label of [new Intl.NumberFormat(locale, { style: "currency", currency: "USD" }).format(12.99),
      ...(locale === "en-US" ? ["Paid", "Partially refunded", "Amount (minor units)"] : ["已支付", "部分退款", "金额（最小货币单位）"])]) {
      assert.ok(html.includes(label), label)
    }
  }
})

test("credit confirmations keep the sign and exact localized magnitude", async () => {
  const { CreditConfirmation } = await import("../components/admin/credit-adjustments-console.tsx")
  for (const locale of ["en-US", "zh-CN"]) {
    for (const sign of ["-", "+"]) {
      const input = { workspaceId: "workspace", businessRef: "adjustment", kind: "adjustment" as const, credits: (sign === "-" ? "-" : "") + entry.amount,
        sourceLotId: "lot", reason: "correction", evidenceRef: "record" }
      const html = renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) },
        createElement(CreditConfirmation, { input, onCancel() {}, onConfirm() {} })))
      assert.ok(html.includes(sign + "9,007,199,254,740,993"))
    }
  }
})

test("platform configuration versions display revision and state in the selected language", async () => {
  const { PlatformConfigVersionLabel } = await import("../components/admin/platform-config-console.tsx")
  for (const [locale, text] of [["en-US", "Published"], ["zh-CN", "已发布"]]) {
    const html = renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) },
      createElement(PlatformConfigVersionLabel, { version: { revision: 2000, state: "published", reason: "audit record" } })))
    for (const expected of [text, "2,000", "audit record"]) assert.ok(html.includes(expected), expected)
  }
})
