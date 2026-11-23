export default async function BlogPostPage({ params }: { params: Promise<{ locale: string; slug: string }> }) {
  const { locale, slug } = await params
  return <main className="mx-auto max-w-3xl px-6 py-16"><p className="text-sm text-muted-foreground">{locale}</p><h1 className="mt-3 text-4xl font-semibold">{slug}</h1><p className="mt-6 text-muted-foreground">SaaSForge content is managed through the publishing workflow.</p></main>
}
