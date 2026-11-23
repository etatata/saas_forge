import type { components, paths } from "../src/schema.d.ts"

// These errors protect wire precision: JSON numbers cannot carry arbitrary bigint amounts.
const credits: components["schemas"]["Credits"] = "9007199254740993"
const decimal: components["schemas"]["Decimal"] = "126.80000001"
// @ts-expect-error Credits must remain a decimal string over the wire.
const numericCredits: components["schemas"]["Credits"] = 9007199254740993
// @ts-expect-error Monetary amounts must not be JSON numbers.
const numericAmount: components["schemas"]["AmountMinor"] = 6900
const page: components["schemas"]["PageInfo"] = { nextCursor: null }
// @ts-expect-error An unknown identity domain must not grant a session.
const unknownDomain: components["schemas"]["Session"]["identityDomain"] = "owner"
type SessionResponse = paths["/auth/session"]["get"]["responses"][200]["content"]["application/json"]
const session: SessionResponse = {
  userId: "91b5e785-bf44-4cd6-8a7b-4291fbc99000",
  identityDomain: "merchant",
  permissions: [],
  email: "owner@example.test",
  expiresAt: "2026-11-08T00:00:00Z",
  reauthenticatedAt: null,
}
void [credits, decimal, numericCredits, numericAmount, page, unknownDomain, session]
