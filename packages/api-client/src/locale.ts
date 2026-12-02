export const supportedLocales = ["zh-CN", "en-US"] as const
export type Locale = (typeof supportedLocales)[number]
export const defaultLocale: Locale = "en-US"

export function resolveLocale(value: string | undefined): Locale {
  return supportedLocales.includes(value as Locale) ? value as Locale : defaultLocale
}
