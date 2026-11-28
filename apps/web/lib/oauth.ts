export const oauthStorageKey = "saasforge.oauth"

export type OAuthProvider = "google" | "github"
export type OAuthStorage = {
  provider: OAuthProvider
  redirectURI: string
  codeVerifier: string
  returnTo?: string
}

export function createOAuthVerifier() {
  const bytes = new Uint8Array(32)
  crypto.getRandomValues(bytes)
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "")
}

export function isOAuthProvider(value: string | null): value is OAuthProvider {
  return value === "google" || value === "github"
}

export function safeOAuthReturnTo(value: string | null, locale: string) {
  if (value && value.startsWith("/") && !value.startsWith("//")) return value
  return `/${locale}/app`
}
