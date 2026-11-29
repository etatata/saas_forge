import { InvitedRegistration } from "@/components/auth/invited-registration"
import { PublicRegistration } from "@/components/auth/public-registration"
import { siteConfigForLocale } from "@/lib/site-config"

export default async function RegisterPage({ params, searchParams }: { params: Promise<{ locale: string }>; searchParams?: Promise<{ token?: string }> }) {
  const { locale } = await params
  const query = searchParams ? await searchParams : {}
  const config = siteConfigForLocale(locale)
  const isEnglish = config.locale === "en-US"
  const invited = Boolean(query.token)
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? `Create your ${config.brandName} account` : `创建 ${config.brandName} 账户`}</h1><p className="mt-3 text-sm text-muted-foreground">{invited ? (isEnglish ? "Complete the invitation to join your workspace." : "完成邀请后加入工作空间。") : (isEnglish ? "Sign up with your email and verify it before signing in." : "使用邮箱注册，并在登录前完成验证。")}</p><div className="mt-8">{invited ? <InvitedRegistration locale={config.locale} /> : <PublicRegistration locale={config.locale} />}</div></main>
}
