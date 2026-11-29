import { createElement } from "react"
import type { ReactNode } from "react"
import { defaultSiteConfig, resolveSiteConfig, type SiteConfig } from "../site-config.ts"

export type SupportedLocale = "zh-CN" | "en-US"
export type LandingTemplateKey = "default"

export type LandingTemplateContext = {
  locale: SupportedLocale
  preview?: boolean
  config?: SiteConfig
}

export type LandingTemplateManifest = {
  key: LandingTemplateKey
  version: number
  locales: readonly SupportedLocale[]
  seo: { title: Record<SupportedLocale, string>; description: Record<SupportedLocale, string>; indexable: boolean }
  render: (context: LandingTemplateContext) => ReactNode
}

function DefaultLandingTemplate({ locale, config: providedConfig }: LandingTemplateContext) {
  const config = providedConfig ?? resolveSiteConfig()
  const isEnglish = locale === "en-US"
  const items = isEnglish ? ["Identity", "Billing", "AI credits", "Operations"] : ["用户认证", "订阅支付", "AI credits", "运营后台"]
  return createElement("main", { className: "mx-auto flex max-w-6xl flex-col gap-16 px-6 py-20" },
    createElement("section", { className: "max-w-3xl space-y-6" },
      createElement("p", { className: "text-sm font-medium text-primary" }, config.brandName),
      createElement("h1", { className: "text-4xl font-semibold tracking-tight sm:text-6xl" }, isEnglish ? "Build your SaaS product on a reliable foundation." : "基于可靠基础，快速构建 SaaS 产品。"),
      createElement("p", { className: "text-lg text-muted-foreground" }, config.seo.description[locale]),
      createElement("div", { className: "flex flex-wrap gap-3" },
        createElement("a", { href: `/${locale}/register`, className: "rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground" }, isEnglish ? "Start building" : "开始构建"),
        createElement("a", { href: `/${locale}/pricing`, className: "rounded-md border px-4 py-2 text-sm font-medium" }, isEnglish ? "View pricing" : "查看定价")),
    ),
    createElement("section", { className: "grid gap-4 sm:grid-cols-2 lg:grid-cols-4" }, items.map((item) => createElement("div", { key: item, className: "rounded-xl border bg-card p-5 shadow-sm" }, createElement("h2", { className: "font-medium" }, item)))),
  )
}

export const landingTemplateRegistry: Readonly<Record<LandingTemplateKey, LandingTemplateManifest>> = {
  default: {
    key: "default", version: 1, locales: ["zh-CN", "en-US"],
    seo: {
      title: defaultSiteConfig.seo.title,
      description: defaultSiteConfig.seo.description,
      indexable: defaultSiteConfig.seo.indexable,
    },
    render: (context) => createElement(DefaultLandingTemplate, context),
  },
}

export function resolveLocale(value: string): SupportedLocale {
  return value === "en-US" ? "en-US" : "zh-CN"
}

export function resolveLandingTemplate(key: unknown, locale: string): LandingTemplateManifest {
  const requested = typeof key === "string" ? landingTemplateRegistry[key as LandingTemplateKey] : undefined
  if (requested && requested.locales.includes(resolveLocale(locale))) return requested
  return landingTemplateRegistry.default
}

export function validateLandingTemplate(manifest: Partial<LandingTemplateManifest>): string[] {
  const errors: string[] = []
  if (!manifest.key || !landingTemplateRegistry[manifest.key]) errors.push("template key is not registered")
  if (!Number.isInteger(manifest.version) || manifest.version! < 1) errors.push("template version is invalid")
  if (!manifest.render) errors.push("template render entry is missing")
  if (!manifest.locales?.length) errors.push("template locale capability is missing")
  if (!manifest.seo?.indexable || !manifest.seo.title || !manifest.seo.description) errors.push("template SEO declaration is incomplete")
  return errors
}
