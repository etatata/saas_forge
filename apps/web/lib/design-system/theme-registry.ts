export const THEME_KEYS = ["saasforge-default", "saasforge-midnight"] as const
export type ThemeKey = (typeof THEME_KEYS)[number]
export type AppearanceMode = "light" | "dark"

export const SEMANTIC_TOKEN_KEYS = [
  "background", "foreground", "card", "cardForeground", "popover", "popoverForeground",
  "primary", "primaryForeground", "secondary", "secondaryForeground", "muted", "mutedForeground",
  "accent", "accentForeground", "destructive", "border", "input", "ring",
  "chart1", "chart2", "chart3", "chart4", "chart5", "sidebar", "sidebarForeground",
  "sidebarPrimary", "sidebarPrimaryForeground", "sidebarAccent", "sidebarAccentForeground",
  "sidebarBorder", "sidebarRing",
] as const
export type SemanticTokenKey = (typeof SEMANTIC_TOKEN_KEYS)[number]
export type SemanticTokens = Record<SemanticTokenKey, string>

export type ThemeAccessibility = {
  minimumTextContrast: number
  minimumFocusContrast: number
  disabledState: "distinct"
  reducedMotion: "supported"
}

export type ThemeManifest = {
  key: ThemeKey
  version: number
  label: string
  font: { sans: string; mono: string; heading: string }
  radius: string
  iconLibrary: "lucide"
  appearanceModes: readonly AppearanceMode[]
  tokens: Record<AppearanceMode, SemanticTokens>
  accessibility: ThemeAccessibility
}

const neutralLight: SemanticTokens = {
  background: "oklch(1 0 0)", foreground: "oklch(0.145 0 0)", card: "oklch(1 0 0)", cardForeground: "oklch(0.145 0 0)",
  popover: "oklch(1 0 0)", popoverForeground: "oklch(0.145 0 0)", primary: "oklch(0.852 0.199 91.936)", primaryForeground: "oklch(0.421 0.095 57.708)",
  secondary: "oklch(0.967 0.001 286.375)", secondaryForeground: "oklch(0.21 0.006 285.885)", muted: "oklch(0.97 0 0)", mutedForeground: "oklch(0.556 0 0)",
  accent: "oklch(0.97 0 0)", accentForeground: "oklch(0.205 0 0)", destructive: "oklch(0.577 0.245 27.325)", border: "oklch(0.922 0 0)", input: "oklch(0.922 0 0)", ring: "oklch(0.708 0 0)",
  chart1: "oklch(0.87 0 0)", chart2: "oklch(0.556 0 0)", chart3: "oklch(0.439 0 0)", chart4: "oklch(0.371 0 0)", chart5: "oklch(0.269 0 0)",
  sidebar: "oklch(0.985 0 0)", sidebarForeground: "oklch(0.145 0 0)", sidebarPrimary: "oklch(0.681 0.162 75.834)", sidebarPrimaryForeground: "oklch(0.987 0.026 102.212)", sidebarAccent: "oklch(0.97 0 0)", sidebarAccentForeground: "oklch(0.205 0 0)", sidebarBorder: "oklch(0.922 0 0)", sidebarRing: "oklch(0.708 0 0)",
}

const neutralDark: SemanticTokens = {
  background: "oklch(0.145 0 0)", foreground: "oklch(0.985 0 0)", card: "oklch(0.205 0 0)", cardForeground: "oklch(0.985 0 0)",
  popover: "oklch(0.205 0 0)", popoverForeground: "oklch(0.985 0 0)", primary: "oklch(0.795 0.184 86.047)", primaryForeground: "oklch(0.421 0.095 57.708)",
  secondary: "oklch(0.274 0.006 286.033)", secondaryForeground: "oklch(0.985 0 0)", muted: "oklch(0.269 0 0)", mutedForeground: "oklch(0.708 0 0)",
  accent: "oklch(0.269 0 0)", accentForeground: "oklch(0.985 0 0)", destructive: "oklch(0.704 0.191 22.216)", border: "oklch(1 0 0 / 10%)", input: "oklch(1 0 0 / 15%)", ring: "oklch(0.556 0 0)",
  chart1: "oklch(0.87 0 0)", chart2: "oklch(0.556 0 0)", chart3: "oklch(0.439 0 0)", chart4: "oklch(0.371 0 0)", chart5: "oklch(0.269 0 0)",
  sidebar: "oklch(0.205 0 0)", sidebarForeground: "oklch(0.985 0 0)", sidebarPrimary: "oklch(0.795 0.184 86.047)", sidebarPrimaryForeground: "oklch(0.421 0.095 57.708)", sidebarAccent: "oklch(0.269 0 0)", sidebarAccentForeground: "oklch(0.985 0 0)", sidebarBorder: "oklch(1 0 0 / 10%)", sidebarRing: "oklch(0.556 0 0)",
}

const makeManifest = (key: ThemeKey, label: string, tokens: Record<AppearanceMode, SemanticTokens>): ThemeManifest => ({
  key, version: 1, label, font: { sans: "Inter", mono: "Geist Mono", heading: "Inter" }, radius: "0.625rem", iconLibrary: "lucide",
  appearanceModes: ["light", "dark"], tokens, accessibility: { minimumTextContrast: 4.5, minimumFocusContrast: 3, disabledState: "distinct", reducedMotion: "supported" },
})

export const themeRegistry: Readonly<Record<ThemeKey, ThemeManifest>> = {
  "saasforge-default": makeManifest("saasforge-default", "SaaSForge Default", { light: neutralLight, dark: neutralDark }),
  "saasforge-midnight": makeManifest("saasforge-midnight", "SaaSForge Midnight", { light: neutralLight, dark: neutralDark }),
}

export const DEFAULT_THEME_KEY: ThemeKey = "saasforge-default"

export function isThemeKey(value: unknown): value is ThemeKey {
  return typeof value === "string" && (THEME_KEYS as readonly string[]).includes(value)
}

export function resolveTheme(value: unknown): ThemeManifest {
  return isThemeKey(value) ? themeRegistry[value] : themeRegistry[DEFAULT_THEME_KEY]
}

export function resolveAppearance(value: unknown): "light" | "dark" | "system" {
  return value === "light" || value === "dark" || value === "system" ? value : "system"
}

export function validateThemeManifest(manifest: unknown): string[] {
  if (!manifest || typeof manifest !== "object") return ["manifest must be an object"]
  const candidate = manifest as Partial<ThemeManifest>
  const errors: string[] = []
  if (!isThemeKey(candidate.key)) errors.push("key is not registered")
  if (!Number.isInteger(candidate.version) || candidate.version! < 1) errors.push("version must be a positive integer")
  if (!candidate.font?.sans || !candidate.font.mono || !candidate.font.heading) errors.push("font is incomplete")
  if (candidate.iconLibrary !== "lucide") errors.push("iconLibrary is not registered")
  for (const mode of ["light", "dark"] as const) {
    const tokens = candidate.tokens?.[mode]
    if (!tokens) { errors.push(`${mode} tokens are missing`); continue }
    for (const key of SEMANTIC_TOKEN_KEYS) if (!tokens[key]) errors.push(`${mode}.${key} is missing`)
  }
  errors.push(...validateThemeAccessibility(candidate))
  return [...new Set(errors)]
}

export function validateThemeAccessibility(manifest: Partial<ThemeManifest>): string[] {
  const accessibility = manifest.accessibility
  if (!accessibility) return ["accessibility metadata is missing"]
  const errors: string[] = []
  if (accessibility.minimumTextContrast < 4.5) errors.push("minimum text contrast is below 4.5")
  if (accessibility.minimumFocusContrast < 3) errors.push("minimum focus contrast is below 3")
  if (accessibility.disabledState !== "distinct") errors.push("disabled state must be distinct")
  if (accessibility.reducedMotion !== "supported") errors.push("reduced motion must be supported")
  return errors
}

export function validatePublishedTheme(manifest: unknown): string[] {
  return validateThemeManifest(manifest)
}
