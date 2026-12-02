import { DEFAULT_THEME_KEY, resolveTheme, type ThemeKey } from "./design-system/theme-registry.ts"
import { defaultLocale } from "./i18n.ts"
import { resolveLandingTemplate, resolveLocale, type LandingTemplateKey, type SupportedLocale } from "./landing/templates.ts"

export type SiteDesignConfig = {
  environment: string
  scopeType: "global" | "workspace"
  scopeId: string
  locale: SupportedLocale
  themeKey: ThemeKey
  templateKey: LandingTemplateKey
  version: number
  status: "published"
}

const DEFAULT_CONFIG: SiteDesignConfig = { environment: process.env.NODE_ENV ?? "development", scopeType: "global", scopeId: "global", locale: defaultLocale, themeKey: DEFAULT_THEME_KEY, templateKey: "default", version: 1, status: "published" }

export function resolvePublishedSiteDesign(locale: string, input?: Partial<SiteDesignConfig>): SiteDesignConfig {
  const normalizedLocale = resolveLocale(locale)
  const candidate = { ...DEFAULT_CONFIG, ...input, locale: normalizedLocale }
  const theme = resolveTheme(candidate.themeKey)
  const template = resolveLandingTemplate(candidate.templateKey, normalizedLocale)
  return { ...candidate, themeKey: theme.key, templateKey: template.key, version: Number.isInteger(candidate.version) && candidate.version > 0 ? candidate.version : 1 }
}

export function publicSiteDesign(locale: string, input?: Partial<SiteDesignConfig>) {
  const config = resolvePublishedSiteDesign(locale, input)
  return { locale: config.locale, themeKey: config.themeKey, templateKey: config.templateKey, version: config.version }
}

export function siteDesignCacheTag(config: SiteDesignConfig): string {
  return `site-design:${config.environment}:${config.scopeType}:${config.scopeId}:${config.locale}:v${config.version}`
}
