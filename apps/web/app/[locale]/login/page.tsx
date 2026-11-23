export default async function LoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? "Sign in" : "登录"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "Use email, Google, GitHub, or a magic link." : "支持邮箱、Google、GitHub 或魔法链接。"}</p><form className="mt-8 space-y-4"><input type="email" placeholder={isEnglish ? "Email" : "邮箱"} className="w-full rounded-md border bg-background px-3 py-2" /><button className="w-full rounded-md bg-primary px-4 py-2 text-primary-foreground">{isEnglish ? "Continue" : "继续"}</button></form></main>
}
