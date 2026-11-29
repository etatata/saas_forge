import { resolveSiteConfig } from "./site-config.ts"

const productName = resolveSiteConfig().brandName

export const messages = {
  "zh-CN": {
    productName,
    signIn: "登录",
    pricing: "定价",
    blog: "博客",
  },
  "en-US": {
    productName,
    signIn: "Sign in",
    pricing: "Pricing",
    blog: "Blog",
  },
} as const

export type MessageLocale = keyof typeof messages

export function getMessages(locale: string) {
  return messages[locale as MessageLocale] ?? messages["zh-CN"]
}
