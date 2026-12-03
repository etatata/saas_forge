import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"

const root = readFileSync(new URL("../../../contracts/openapi/root.yaml", import.meta.url), "utf8")
const identity = readFileSync(new URL("../../../contracts/openapi/components/identity.yaml", import.meta.url), "utf8")

test("user identity contract exposes invitation, OAuth and session recovery routes", () => {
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
    assert.ok(root.includes(route), `missing identity route ${route}`)
  }
  assert.match(root, /UserSession:\s*\n\s+\$ref: \.\/components\/identity\.yaml#\/securitySchemes\/UserSession/)
  assert.match(identity, /UserSession:\s*\n\s+type: apiKey,?/) 
  assert.match(identity, /AdminSession:\s*\n\s+type: apiKey,?/) 
})

test("admin reauthentication contract requires a six-digit MFA code", () => {
  assert.match(root, /AdminReauthInput:\s*\n\s+\$ref: .*identity\.yaml#\/schemas\/AdminReauthInput/)
  assert.match(identity, /AdminReauthInput:\s*\n[\s\S]*required:\s*\n\s+- code[\s\S]*pattern: '\^\[0-9\]\{6\}\$'/)
})
