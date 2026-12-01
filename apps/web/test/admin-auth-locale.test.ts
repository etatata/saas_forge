import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("localized admin auth pages pass the current locale to auth components", () => {
  const login = read("app/[locale]/(admin)/admin/(auth)/login/page.tsx")
  const activate = read("app/[locale]/(admin)/admin/(auth)/activate/page.tsx")
  const reset = read("app/[locale]/(admin)/admin/(auth)/reset-password/page.tsx")
  const verify = read("app/[locale]/(admin)/admin/(auth)/verify-email/page.tsx")
  for (const source of [login, activate, reset, verify]) assert.match(source, /params|locale/)
  assert.match(login, /locale/)
  assert.match(activate, /locale/)
  assert.match(reset, /locale/)
  assert.match(verify, /locale/)
})

test("admin auth component links use the locale-aware route helper", () => {
  const auth = read("components/auth/auth-panel.tsx")
  const activation = read("components/admin/admin-activation.tsx")
  assert.match(auth, /adminLocalePath/)
  assert.match(activation, /adminLocalePath/)
})

test("admin auth fallback links use the locale-first route", () => {
  const auth = read("components/auth/auth-panel.tsx")
  assert.match(auth, /login: "\/zh-CN\/admin\/login"/)
  assert.match(auth, /href: "\/zh-CN\/admin"/)
})
