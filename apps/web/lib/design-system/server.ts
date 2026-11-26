import { cookies } from "next/headers"

import { DEFAULT_THEME_KEY, resolveTheme, type ThemeKey } from "./theme-registry"

export async function resolvePublishedThemeKey(): Promise<ThemeKey> {
  const requested = (await cookies()).get("saasforge_theme")?.value
  return resolveTheme(requested).key
}

export function resolveThemeKey(value: unknown): ThemeKey {
  return resolveTheme(value).key
}

export { DEFAULT_THEME_KEY }
