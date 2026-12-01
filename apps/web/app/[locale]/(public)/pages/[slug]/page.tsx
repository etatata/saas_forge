export default async function ContentPage({ params }: { params: Promise<{ locale: string; slug: string }> }) {
  const { slug } = await params
  return <main className="mx-auto max-w-4xl px-6 py-16"><h1 className="text-4xl font-semibold">{slug}</h1><p className="mt-6 text-muted-foreground">Published SaaSForge content.</p></main>
}
