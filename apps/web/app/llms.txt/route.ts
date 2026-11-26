import { resolveLandingTemplate } from "@/lib/landing/templates"
import { resolvePublishedSiteDesign } from "@/lib/site-design"

export function GET() {
  const config = resolvePublishedSiteDesign("en-US")
  const template = resolveLandingTemplate(config.templateKey, config.locale)
  if (!template.seo.indexable) return new Response("Not found", { status: 404, headers: { "Cache-Control": "no-store" } })
  const body = [
    "# SaaSForge",
    "",
    "> A reusable SaaS foundation with authentication, billing, credits, AI providers, email, CMS, and operations.",
    "",
    "- [中文首页](/zh-CN)",
    "- [English home](/en-US)",
    "- [Pricing](/en-US/pricing)",
    "- [Blog](/en-US/blog)",
  ].join("\\n")
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "public, max-age=3600" } })
}
