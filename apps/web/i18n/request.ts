import { createRequire } from "node:module"
import { getRequestConfig } from "next-intl/server"
import { defaultLocale as sharedDefaultLocale, supportedLocales as sharedSupportedLocales, type Locale } from "../lib/i18n.ts"

const require = createRequire(import.meta.url)

export const supportedLocales = sharedSupportedLocales
export type AppLocale = (typeof supportedLocales)[number]
export const defaultLocale: AppLocale = sharedDefaultLocale

export type AppMessages = Record<string, unknown>

type MessageRecord = Record<string, unknown>

function isMessageRecord(value: unknown): value is MessageRecord {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value)
}

function setNestedMessage(target: MessageRecord, segments: string[], value: unknown, path: string) {
  const [segment, ...remaining] = segments
  if (!segment) return
  if (!remaining.length) {
    const existing = target[segment]
    if (existing !== undefined && isMessageRecord(existing) && isMessageRecord(value)) {
      target[segment] = mergeMessageRecords(existing, value, path)
      return
    }
    if (existing !== undefined && existing !== value) throw new Error(`Conflicting message keys at ${path}`)
    target[segment] = value
    return
  }
  const child = target[segment]
  if (child !== undefined && !isMessageRecord(child)) throw new Error(`Conflicting message keys at ${path}`)
  const nested = isMessageRecord(child) ? child : {}
  target[segment] = nested
  setNestedMessage(nested, remaining, value, path)
}

function mergeMessageRecords(target: MessageRecord, source: MessageRecord, parentPath = "") {
  for (const [key, value] of Object.entries(source)) {
    const path = parentPath ? `${parentPath}.${key}` : key
    const normalized = normalizeMessageValue(value, path)
    if (key.includes(".")) setNestedMessage(target, key.split("."), normalized, path)
    else {
      const existing = target[key]
      if (existing !== undefined && isMessageRecord(existing) && isMessageRecord(normalized)) target[key] = mergeMessageRecords(existing, normalized, path)
      else if (existing !== undefined && existing !== normalized) throw new Error(`Conflicting message keys at ${path}`)
      else target[key] = normalized
    }
  }
  return target
}

function normalizeMessageValue(value: unknown, path: string): unknown {
  if (Array.isArray(value)) return value.map((item, index) => normalizeMessageValue(item, `${path}.${index}`))
  if (isMessageRecord(value)) return mergeMessageRecords({}, value, path)
  return value
}

function normalizeMessageCatalog(value: unknown): AppMessages {
  if (!isMessageRecord(value)) throw new Error("Message catalog must be an object")
  return mergeMessageRecords({}, value)
}

const zhCN = normalizeMessageCatalog(require("../messages/zh-CN.json"))
const enUS = normalizeMessageCatalog(require("../messages/en-US.json"))

export function isAppLocale(value: string | undefined): value is AppLocale {
  return sharedSupportedLocales.includes(value as Locale)
}

export async function loadMessages(locale: string): Promise<AppMessages> {
  if (locale === "zh-CN") return zhCN
  if (locale === "en-US") return enUS
  throw new Error(`Unsupported locale: ${locale}`)
}

export default getRequestConfig(async ({ requestLocale }) => {
  const requestedLocale = await requestLocale
  const locale = isAppLocale(requestedLocale) ? requestedLocale : defaultLocale
  return { locale, messages: await loadMessages(locale) }
})
