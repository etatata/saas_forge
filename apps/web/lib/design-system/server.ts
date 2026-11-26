import { DEFAULT_THEME_KEY, resolveTheme, type ThemeKey } from "./theme-registry.ts"

export async function resolvePublishedThemeKey(): Promise<ThemeKey> {
  return resolveTheme(process.env.SAASFORGE_PUBLISHED_THEME_KEY).key
}

export function resolveThemeKey(value: unknown): ThemeKey {
  return resolveTheme(value).key
}

export { DEFAULT_THEME_KEY }
