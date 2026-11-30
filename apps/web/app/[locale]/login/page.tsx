import { AuthPanel } from "@/components/auth/auth-panel"

export default async function LoginPage({ params, searchParams }: {
  params: Promise<{ locale: string }>
  searchParams: Promise<{ returnTo?: string | string[] }>
}) {
  const [{ locale }, query] = await Promise.all([params, searchParams])
  const returnTo = typeof query.returnTo === "string" ? query.returnTo : undefined
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? "Sign in" : "登录"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "Use email, Google, GitHub, or a magic link." : "支持邮箱、Google、GitHub 或魔法链接。"}</p><div className="mt-8"><AuthPanel domain="user" locale={locale} returnTo={returnTo} /></div></main>
}
