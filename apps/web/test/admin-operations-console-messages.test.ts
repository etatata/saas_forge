import assert from "node:assert/strict"
import test from "node:test"

import { adminTranslate } from "./admin-intl-provider.ts"

const businessKeys = [
  "platformConfig.title", "platformConfig.description", "platformConfig.storage", "platformConfig.mail", "platformConfig.oauth", "platformConfig.platform",
  "credits.title", "credits.description", "credits.workspaceId", "credits.query", "credits.backToWorkspaces", "credits.readOnly", "credits.operationHistory",
  "payments.ordersTitle", "payments.refundsTitle", "payments.orderId", "payments.refundId", "payments.query", "payments.querying", "payments.empty", "payments.reissue", "payments.approve", "payments.reject",
  "modelCosts.title", "modelCosts.workspaceId", "modelCosts.fromDate", "modelCosts.beforeDate", "modelCosts.timeZone", "modelCosts.purpose", "modelCosts.query",
  "aiCalls.title", "aiCalls.fromDate", "aiCalls.beforeDate", "aiCalls.timeZone", "aiCalls.workspaceId", "aiCalls.jobId", "aiCalls.costPurpose", "aiCalls.query", "aiCalls.empty", "aiCalls.nextPage",
  "tickets.title", "tickets.workspaceId", "tickets.taskId", "tickets.query", "tickets.refresh", "tickets.create", "tickets.empty", "tickets.attribute",
] as const

test("operations admin consoles expose complete messages in both locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    for (const key of businessKeys) assert.notEqual(adminTranslate(locale, `business.${key}`), `business.${key}`)
  }
  assert.equal(adminTranslate("en-US", "business.platformConfig.title"), "Platform configuration")
  assert.equal(adminTranslate("en-US", "business.credits.title"), "Credit adjustments")
  assert.equal(adminTranslate("en-US", "business.payments.ordersTitle"), "Payment orders")
  assert.equal(adminTranslate("en-US", "business.modelCosts.title"), "Model costs")
  assert.equal(adminTranslate("en-US", "business.aiCalls.title"), "AI calls")
  assert.equal(adminTranslate("en-US", "business.tickets.title"), "Tickets")
})
