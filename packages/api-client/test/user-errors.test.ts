import assert from "node:assert/strict"
import test from "node:test"
import { AuthError } from "../src/auth.ts"
import { userAccessLost } from "../src/user-errors.ts"

test("AUTH_REQUIRED is treated as a lost user session", () => {
  assert.equal(userAccessLost(new AuthError("AUTH_REQUIRED")), true)
})
