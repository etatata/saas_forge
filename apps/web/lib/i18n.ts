export const supportedLocales = ["zh-CN", "en-US"] as const
export type Locale = (typeof supportedLocales)[number]

export function resolveLocale(value: string): Locale {
  return supportedLocales.includes(value as Locale) ? (value as Locale) : "zh-CN"
}
