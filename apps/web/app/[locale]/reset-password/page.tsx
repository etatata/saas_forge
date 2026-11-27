import { AuthPanel } from "@/components/auth/auth-panel"

export default async function ResetPasswordPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <main className="mx-auto flex min-h-svh max-w-md items-center px-6 py-20"><section className="w-full space-y-6 rounded-xl border bg-card p-8 text-card-foreground"><h1 className="text-2xl font-semibold">重设密码</h1><AuthPanel domain="merchant" mode="reset_password" locale={locale} /></section></main>
}
