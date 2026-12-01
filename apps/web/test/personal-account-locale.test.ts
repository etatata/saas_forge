import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import { localeSwitchPath } from "../lib/locale-auth.ts"

const component = readFileSync(new URL("../components/account/personal-account.tsx", import.meta.url), "utf8")
const locales = ["zh-CN", "en-US"] as const
const accountKeys = [
  "title",
  "description",
  "profile",
  "securityAndLanguage",
  "password",
  "interfaceLanguage",
  "saveProfile",
  "refreshProfile",
  "uploadAvatar",
]

test("personal account uses the account namespace and the shared language dropdown", () => {
  assert.match(component, /useTranslations\("account"\)/)
  assert.match(component, /LocaleSwitcher/)
  for (const fixedCopy of ["个人账号", "管理个人资料与登录偏好", "更换头像", "保存资料", "界面语言", "English · 未开放"]) {
    assert.doesNotMatch(component, new RegExp(fixedCopy))
  }
})

test("account messages cover both locales", () => {
  for (const locale of locales) {
    const messages = JSON.parse(readFileSync(new URL(`../messages/${locale}.json`, import.meta.url), "utf8")) as { account?: Record<string, string> }
    for (const key of accountKeys) assert.equal(typeof messages.account?.[key], "string", `${locale}.account.${key}`)
  }
})

test("account language switching keeps the page path and safe query parameters", () => {
  const query = new URLSearchParams([["tab", "security"], ["tab", "language"]])
  assert.equal(localeSwitchPath("/en-US/app/account", "zh-CN", query), "/zh-CN/app/account?tab=security&tab=language")
})
