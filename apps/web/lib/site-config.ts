import type { SupportedLocale } from "./landing/templates.ts"
import { defaultLocale } from "./i18n.ts"

export type SitePlanConfig = {
  key: string
  name: Record<SupportedLocale, string>
  monthlyPrice: number
  description: Record<SupportedLocale, string>
}

export type SiteSEOConfig = {
  title: Record<SupportedLocale, string>
  description: Record<SupportedLocale, string>
  indexable: boolean
}

export type SiteConfig = {
  brandName: string
  locales: readonly SupportedLocale[]
  seo: SiteSEOConfig
  plans: readonly SitePlanConfig[]
  providerDefaults: readonly string[]
}

export type SiteConfigInput = Partial<Omit<SiteConfig, "seo">> & {
  seo?: Partial<SiteSEOConfig>
}

const defaultPlans: readonly SitePlanConfig[] = [
  { key: "starter", name: { "zh-CN": "入门版", "en-US": "Starter" }, monthlyPrice: 19, description: { "zh-CN": "适合开始构建产品。", "en-US": "For getting started." } },
  { key: "pro", name: { "zh-CN": "专业版", "en-US": "Pro" }, monthlyPrice: 49, description: { "zh-CN": "适合持续增长的团队。", "en-US": "For growing teams." } },
  { key: "scale", name: { "zh-CN": "规模版", "en-US": "Scale" }, monthlyPrice: 149, description: { "zh-CN": "适合更大规模的运营。", "en-US": "For larger operations." } },
]

export const defaultSiteConfig: SiteConfig = {
  brandName: "SaaSForge",
  locales: ["zh-CN", "en-US"],
  seo: {
    title: { "zh-CN": "SaaSForge 通用 SaaS 模板", "en-US": "SaaSForge SaaS Template" },
    description: { "zh-CN": "认证、计费、credits、AI 和运营后台的通用 SaaS 基础。", "en-US": "A reusable SaaS foundation for identity, billing, credits, AI, and operations." },
    indexable: true,
  },
  plans: defaultPlans,
  providerDefaults: ["openrouter", "replicate", "fal.ai"],
}

function envConfig(): SiteConfigInput {
  const input: SiteConfigInput = {}
  const brandName = process.env.NEXT_PUBLIC_SITE_NAME?.trim()
  if (brandName) input.brandName = brandName

  const locales = process.env.NEXT_PUBLIC_SITE_LOCALES?.split(",").map((value) => value.trim()).filter((value): value is SupportedLocale => value === "zh-CN" || value === "en-US")
  if (locales?.length) input.locales = [...new Set(locales)]

  const providers = process.env.NEXT_PUBLIC_SITE_PROVIDERS?.split(",").map((value) => value.trim()).filter(Boolean)
  if (providers?.length) input.providerDefaults = [...new Set(providers)]

  const indexable = process.env.NEXT_PUBLIC_SITE_SEO_INDEXABLE
  if (indexable === "true" || indexable === "false") input.seo = { indexable: indexable === "true" }

  const plansJSON = process.env.NEXT_PUBLIC_SITE_PLANS_JSON
  if (plansJSON) {
    try {
      const plans = JSON.parse(plansJSON) as SitePlanConfig[]
      if (Array.isArray(plans)) input.plans = plans
    } catch {
      // Invalid environment configuration falls back to the published defaults.
    }
  }
  return input
}

function validPlan(plan: SitePlanConfig): boolean {
  return Boolean(plan && plan.key && Number.isFinite(plan.monthlyPrice) && plan.monthlyPrice >= 0 && plan.name?.["zh-CN"] && plan.name?.["en-US"] && plan.description?.["zh-CN"] && plan.description?.["en-US"])
}

export function resolveSiteConfig(input: SiteConfigInput = {}): SiteConfig {
  const source = { ...envConfig(), ...input }
  const plans = source.plans?.filter(validPlan) ?? defaultPlans
  return {
    brandName: source.brandName?.trim() || defaultSiteConfig.brandName,
    locales: source.locales?.length ? [...new Set(source.locales)] : [...defaultSiteConfig.locales],
    seo: {
      title: { ...defaultSiteConfig.seo.title, ...source.seo?.title },
      description: { ...defaultSiteConfig.seo.description, ...source.seo?.description },
      indexable: source.seo?.indexable ?? defaultSiteConfig.seo.indexable,
    },
    plans: plans.length ? plans.map((plan) => ({ ...plan, name: { ...plan.name }, description: { ...plan.description } })) : defaultPlans,
    providerDefaults: source.providerDefaults?.filter(Boolean).length ? [...new Set(source.providerDefaults.filter(Boolean))] : [...defaultSiteConfig.providerDefaults],
  }
}

export function siteConfigForLocale(locale: SupportedLocale | string, input: SiteConfigInput = {}): SiteConfig & { locale: SupportedLocale } {
  const config = resolveSiteConfig(input)
  const resolvedLocale = config.locales.includes(locale as SupportedLocale) ? locale as SupportedLocale : config.locales.includes(defaultLocale) ? defaultLocale : config.locales[0] ?? defaultLocale
  return { ...config, locale: resolvedLocale }
}
