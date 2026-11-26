import { createHmac, timingSafeEqual } from "node:crypto"

export type PreviewScope = { environment: string; scopeType: "global" | "workspace"; scopeId: string; locale: "zh-CN" | "en-US" }
type PreviewClaims = PreviewScope & { exp: number; nonce: string }

const secret = () => process.env.SITE_DESIGN_PREVIEW_SECRET || "development-preview-secret"
const encode = (value: string) => Buffer.from(value).toString("base64url")
const decode = (value: string) => Buffer.from(value, "base64url").toString("utf8")

export function issuePreviewToken(scope: PreviewScope, ttlSeconds = 300, now = Math.floor(Date.now() / 1000)): string {
  const claims: PreviewClaims = { ...scope, exp: now + Math.max(1, Math.min(ttlSeconds, 900)), nonce: encode(`${now}:${scope.scopeId}`) }
  const payload = encode(JSON.stringify(claims))
  const signature = createHmac("sha256", secret()).update(payload).digest("base64url")
  return `${payload}.${signature}`
}

export function verifyPreviewToken(token: string | undefined, expected: PreviewScope, now = Math.floor(Date.now() / 1000)): boolean {
  if (!token) return false
  const [payload, signature] = token.split(".")
  if (!payload || !signature) return false
  const expectedSignature = createHmac("sha256", secret()).update(payload).digest("base64url")
  if (signature.length !== expectedSignature.length || !timingSafeEqual(Buffer.from(signature), Buffer.from(expectedSignature))) return false
  try {
    const claims = JSON.parse(decode(payload)) as PreviewClaims
    return claims.exp >= now && claims.environment === expected.environment && claims.scopeType === expected.scopeType && claims.scopeId === expected.scopeId && claims.locale === expected.locale
  } catch {
    return false
  }
}

export function previewResponseHeaders() {
  return { "X-Robots-Tag": "noindex, nofollow, noarchive", "Cache-Control": "private, no-store, max-age=0", "Content-Type": "text/html; charset=utf-8" }
}
