export default async function DocsPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-4xl px-6 py-16"><p className="text-sm text-muted-foreground">{locale}</p><h1 className="mt-2 text-3xl font-semibold">{isEnglish ? "Documentation" : "产品文档"}</h1><p className="mt-4 text-muted-foreground">{isEnglish ? "Learn how to configure and run SaaSForge." : "了解如何配置和运行 SaaSForge。"}</p></main>
}
