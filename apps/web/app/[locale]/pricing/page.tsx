export default async function PricingPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  const plans = isEnglish ? ["Starter", "Pro", "Scale"] : ["入门版", "专业版", "规模版"]
  return (
    <main className="mx-auto max-w-6xl px-6 py-16">
      <h1 className="text-3xl font-semibold">{isEnglish ? "Simple plans" : "清晰的计划"}</h1>
      <div className="mt-8 grid gap-4 md:grid-cols-3">
        {plans.map((plan, index) => <article key={plan} className="rounded-xl border p-6"><h2 className="font-medium">{plan}</h2><p className="mt-3 text-3xl font-semibold">${[19, 49, 149][index]}<span className="text-sm font-normal text-muted-foreground">/mo</span></p><p className="mt-4 text-sm text-muted-foreground">{isEnglish ? "Credits and AI capabilities included." : "包含 credits 与 AI 能力。"}</p></article>)}
      </div>
    </main>
  )
}
