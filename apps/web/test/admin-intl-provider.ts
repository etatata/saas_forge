import { createElement, Fragment, type ReactNode } from "react"
import { NextIntlClientProvider } from "./next-intl-stub.ts"
import { readFileSync } from "node:fs"

type MessageRecord = Record<string, unknown>

function normalizeMessages(value: MessageRecord): MessageRecord {
  const target: MessageRecord = {}
  for (const [key, child] of Object.entries(value)) {
    const segments = key.split(".")
    let current = target
    for (const segment of segments.slice(0, -1)) {
      const existing = current[segment]
      current[segment] = existing && typeof existing === "object" && !Array.isArray(existing) ? existing : {}
      current = current[segment] as MessageRecord
    }
    const leaf = segments[segments.length - 1]
    if (child && typeof child === "object" && !Array.isArray(child)) current[leaf] = normalizeMessages(child as MessageRecord)
    else current[leaf] = child
  }
  return target
}

function readCatalog(locale: "zh-CN" | "en-US") {
  const path = new URL(`../messages/${locale}.json`, import.meta.url)
  const raw = JSON.parse(readFileSync(path, "utf8")) as MessageRecord
  return normalizeMessages(raw)
}

const catalogs = {
  "zh-CN": readCatalog("zh-CN"),
  "en-US": readCatalog("en-US"),
} as const

export function withAdminIntl(locale: "zh-CN" | "en-US", ...children: ReactNode[]) {
  const content = children.length === 1 ? children[0] : createElement(Fragment, null, ...children)
  return createElement(NextIntlClientProvider, { locale, messages: catalogs[locale] as Record<string, unknown>, children: content })
}

export function adminTranslate(locale: "zh-CN" | "en-US", key: string) {
  let current: unknown = (catalogs[locale] as MessageRecord).admin
  for (const segment of key.split(".")) {
    if (!current || typeof current !== "object" || Array.isArray(current)) return key
    current = (current as Record<string, unknown>)[segment]
  }
  return typeof current === "string" ? current : key
}
