import { defineRouting } from "next-intl/routing"
import { defaultLocale, supportedLocales } from "../lib/i18n.ts"

export const routing = defineRouting({
  locales: supportedLocales,
  defaultLocale,
  localePrefix: "always",
  localeDetection: false,
})
