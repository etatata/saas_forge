import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("admin fixed-copy entry points consume the next-intl admin namespace", () => {
  const provider = read("components/admin/admin-locale-provider.tsx")
  const shell = read("components/admin/admin-shell.tsx")
  const auth = read("components/admin/admin-auth-page.tsx")
  const boundary = read("components/admin/admin-boundary.tsx")
  const kit = read("components/admin/console-kit.tsx")

  for (const source of [shell, auth, boundary]) {
    assert.match(source, /useSafeTranslations|useTranslations/)
  }
  assert.match(provider, /messages: runtimeMessages/)
  assert.match(kit, /useAdminCopy/)
  assert.doesNotMatch(shell, /adminAuthMessages/)
  assert.doesNotMatch(auth, /adminAuthMessages|getAdminMessages/)
  assert.doesNotMatch(boundary, /adminAuthMessages|adminErrorMessage/)
  assert.doesNotMatch(kit, /\bgetAdminMessage\(/)
  assert.doesNotMatch(kit, /adminPermissionMessage/)
})

test("both locale catalogs contain the complete admin namespace", () => {
  const zh = JSON.parse(read("messages/zh-CN.json"))
  const en = JSON.parse(read("messages/en-US.json"))
  for (const key of ["navigation", "permissions", "errors", "common", "business", "auth"]) {
    assert.ok(zh.admin?.[key], `zh-CN admin.${key}`)
    assert.ok(en.admin?.[key], `en-US admin.${key}`)
  }
})

