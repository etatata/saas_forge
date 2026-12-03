import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const authPanel = readFileSync(new URL("../components/auth/auth-panel.tsx", import.meta.url), "utf8")

test("admin security form submits only MFA code for reauthentication", () => {
  const reauth = authPanel.slice(authPanel.indexOf('action === "reauth"'), authPanel.indexOf('} else {', authPanel.indexOf('action === "reauth"')))
  const adminBranch = reauth.slice(reauth.indexOf('if (domain === "admin")'), reauth.indexOf("else"))
  assert.match(adminBranch, /authRequest\("admin", "reauth", \{ code: text\("code"\) \}\)/)
  assert.doesNotMatch(adminBranch, /password: text\("password"\)/)

  const form = authPanel.slice(authPanel.indexOf('onSubmit={event => perform(event, "reauth")}'), authPanel.indexOf('<form method="post" className="mt-4 space-y-4" onSubmit={event => perform(event, "password")}>'))
  assert.match(form, /domain === "admin" \? field\("code"/)
  assert.match(form, /: field\("password"/)
})
