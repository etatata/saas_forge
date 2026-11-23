import Link from "next/link"

export default async function LocaleHome({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return (
    <main className="mx-auto flex max-w-6xl flex-col gap-16 px-6 py-20">
      <section className="max-w-3xl space-y-6">
        <p className="text-sm font-medium text-primary">SaaSForge</p>
        <h1 className="text-4xl font-semibold tracking-tight sm:text-6xl">
          {isEnglish ? "Build your SaaS product on a reliable foundation." : "基于可靠基础，快速构建 SaaS 产品。"}
        </h1>
        <p className="text-lg text-muted-foreground">
          {isEnglish
            ? "Authentication, billing, credits, AI providers, email, content, and operations in one reusable template."
            : "认证、订阅支付、credits、AI 供应商、邮件、内容和运营后台，集中在一个可复用模板中。"}
        </p>
        <div className="flex flex-wrap gap-3">
          <Link href={`/${locale}/register`} className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground">
            {isEnglish ? "Start building" : "开始构建"}
          </Link>
          <Link href={`/${locale}/pricing`} className="rounded-md border px-4 py-2 text-sm font-medium">
            {isEnglish ? "View pricing" : "查看定价"}
          </Link>
        </div>
      </section>
      <section className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {(isEnglish ? ["Identity", "Billing", "AI credits", "Operations"] : ["用户认证", "订阅支付", "AI credits", "运营后台"]).map((item) => (
          <div key={item} className="rounded-xl border bg-card p-5 shadow-sm"><h2 className="font-medium">{item}</h2></div>
        ))}
      </section>
    </main>
  )
}
