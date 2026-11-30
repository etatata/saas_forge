import assert from "node:assert/strict"
import test from "node:test"

import { getAdminMessage } from "../lib/admin-messages.ts"

const businessKeys = [
  "platformConfig.title",
  "platformConfig.description",
  "platformConfig.storage",
  "platformConfig.mail",
  "platformConfig.oauth",
  "platformConfig.platform",
  "credits.title",
  "credits.description",
  "credits.workspaceId",
  "credits.query",
  "credits.backToWorkspaces",
  "credits.readOnly",
  "credits.operationHistory",
  "payments.ordersTitle",
  "payments.refundsTitle",
  "payments.orderId",
  "payments.refundId",
  "payments.query",
  "payments.querying",
  "payments.empty",
  "payments.reissue",
  "payments.approve",
  "payments.reject",
  "modelCosts.title",
  "modelCosts.workspaceId",
  "modelCosts.fromDate",
  "modelCosts.beforeDate",
  "modelCosts.timeZone",
  "modelCosts.purpose",
  "modelCosts.query",
  "aiCalls.title",
  "aiCalls.fromDate",
  "aiCalls.beforeDate",
  "aiCalls.timeZone",
  "aiCalls.workspaceId",
  "aiCalls.jobId",
  "aiCalls.costPurpose",
  "aiCalls.query",
  "aiCalls.empty",
  "aiCalls.nextPage",
  "tickets.title",
  "tickets.workspaceId",
  "tickets.taskId",
  "tickets.query",
  "tickets.refresh",
  "tickets.create",
  "tickets.empty",
  "tickets.attribute",
] as const

test("operations admin consoles expose typed messages in both locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    for (const key of businessKeys) {
      const value = getAdminMessage(locale, `business.${key}`)
      assert.notEqual(value, `business.${key}`)
      assert.notEqual(value, "The operation could not be completed.")
      assert.notEqual(value, "操作失败，请稍后重试。")
    }
  }

  assert.equal(getAdminMessage("en-US", "business.platformConfig.title"), "Platform configuration")
  assert.equal(getAdminMessage("en-US", "business.credits.title"), "Credit adjustments")
  assert.equal(getAdminMessage("en-US", "business.payments.ordersTitle"), "Payment orders")
  assert.equal(getAdminMessage("en-US", "business.modelCosts.title"), "Model costs")
  assert.equal(getAdminMessage("en-US", "business.aiCalls.title"), "AI calls")
  assert.equal(getAdminMessage("en-US", "business.tickets.title"), "Tickets")
})

