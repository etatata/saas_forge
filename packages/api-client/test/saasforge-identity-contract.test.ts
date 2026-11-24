import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"

const contract = readFileSync(new URL("../../../contracts/openapi/saasforge-root.yaml", import.meta.url), "utf8")

test("SaaSForge identity contract exposes invitation, OAuth and session recovery routes", () => {
  for (const route of [
    "/auth/register:",
    "/auth/email/verify:",
    "/auth/password-reset:",
    "/auth/password-reset/consume:",
    "/auth/oauth/{provider}:",
    "/auth/oauth/{provider}/callback:",
    "/auth/csrf:",
    "/auth/reauth:",
    "/auth/logout:",
  ]) {
    assert.ok(contract.includes(route), `missing identity route ${route}`)
  }
  assert.match(contract, /AdminSession:\s*\{ type: apiKey, in: cookie/)
  assert.match(contract, /UserSession:\s*\{ type: apiKey, in: cookie/)
})

