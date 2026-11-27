import { InvitedRegistration } from "@/components/auth/invited-registration"

export default async function RegisterPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-3xl font-semibold">{isEnglish ? "Create your account" : "创建账户"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "Use an invitation to create your account." : "请使用有效邀请创建账户。"}</p><div className="mt-8"><InvitedRegistration locale={locale} /></div></main>
}
