import { createRequire } from "node:module"
import { getRequestConfig } from "next-intl/server"

const require = createRequire(import.meta.url)
const zhCN = require("../messages/zh-CN.json") as AppMessages
const enUS = require("../messages/en-US.json") as AppMessages

export const supportedLocales = ["zh-CN", "en-US"] as const
export type AppLocale = (typeof supportedLocales)[number]
export const defaultLocale: AppLocale = "zh-CN"

export type AppMessages = Record<string, unknown>

export function isAppLocale(value: string | undefined): value is AppLocale {
  return value === "zh-CN" || value === "en-US"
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
