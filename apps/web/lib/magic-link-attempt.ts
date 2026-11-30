import type { consumeMagicLink } from "../../../packages/api-client/src/auth"
import type { Locale } from "./i18n"

// A locale change remounts the page in the same browser document. Both pages
// must observe the same result, including a rejection for an expired link.
type Attempt = { token: string; locale: Locale; result?: ReturnType<typeof consumeMagicLink> }
let current: Attempt | undefined

export function magicLinkAttempt(token: string, locale: Locale) {
  if (current?.token !== token) current = { token, locale }
  return current
}
