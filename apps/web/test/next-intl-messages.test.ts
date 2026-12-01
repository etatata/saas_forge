import assert from "node:assert/strict"
import test from "node:test"
import { loadMessages } from "../i18n/request.ts"

const requiredNamespaces = ["common", "public", "auth", "userConsole", "workspace", "billing", "notifications", "errors", "admin", "metadata"]

function flatten(value: unknown, prefix = "") {
  const result = new Map<string, string>()
  if (!value || typeof value !== "object") return result
  for (const [key, child] of Object.entries(value)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (typeof child === "string") result.set(path, child)
    else for (const [nestedKey, nestedValue] of flatten(child, path)) result.set(nestedKey, nestedValue)
  }
  return result
}

function placeholders(value: string) {
  return [...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(match => match[1]).sort()
}

test("locale loader accepts the two supported locales and rejects unknown locales", async () => {
  assert.ok((await loadMessages("zh-CN")).common)
  assert.ok((await loadMessages("en-US")).common)
  await assert.rejects(loadMessages("fr-FR"), /unsupported locale/i)
})

test("message namespaces, keys and ICU placeholders stay aligned", async () => {
  const zh = await loadMessages("zh-CN")
  const en = await loadMessages("en-US")
  for (const namespace of requiredNamespaces) {
    assert.ok(zh[namespace], `zh-CN is missing ${namespace}`)
    assert.ok(en[namespace], `en-US is missing ${namespace}`)
  }
  const zhKeys = flatten(zh)
  const enKeys = flatten(en)
  assert.deepEqual([...zhKeys.keys()].sort(), [...enKeys.keys()].sort())
  for (const [key, value] of zhKeys) assert.deepEqual(placeholders(value), placeholders(enKeys.get(key) ?? ""), key)
})
