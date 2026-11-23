import test from "node:test"
import assert from "node:assert/strict"

import { formatCurrency, formatNumber } from "../lib/format.ts"

test("format helpers use the requested locale", () => {
  assert.match(formatNumber(1234, "en-US"), /1,234/)
  assert.match(formatCurrency(1299, "USD", "en-US"), /12\.99/)
})
