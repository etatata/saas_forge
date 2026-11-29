import { resolveSiteConfig } from "@/lib/site-config"

export function GET() {
  const config = resolveSiteConfig()
  if (!config.seo.indexable) return new Response("Not found", { status: 404, headers: { "Cache-Control": "no-store" } })
  const body = [
    `# ${config.brandName}`,
    "",
    `> ${config.seo.description["en-US"]}`,
    "",
    "- [中文首页](/zh-CN)",
    "- [English home](/en-US)",
    "- [Pricing](/en-US/pricing)",
    "- [Blog](/en-US/blog)",
  ].join("\\n")
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "public, max-age=3600" } })
}
