export default async function RegisterPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? "Create your account" : "创建账户"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "Start with a reusable SaaS foundation." : "从通用 SaaS 基础开始。"}</p><form className="mt-8 space-y-4"><input type="email" placeholder={isEnglish ? "Email" : "邮箱"} className="w-full rounded-md border bg-background px-3 py-2" /><input type="password" placeholder={isEnglish ? "Password" : "密码"} className="w-full rounded-md border bg-background px-3 py-2" /><button className="w-full rounded-md bg-primary px-4 py-2 text-primary-foreground">{isEnglish ? "Create account" : "创建账户"}</button></form></main>
}
