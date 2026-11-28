import { OAuthCallbackHandler } from "@/components/auth/oauth-callback-handler"

export default async function OAuthCallbackPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  const isEnglish = locale === "en-US"
  return <main className="mx-auto max-w-md px-6 py-20"><h1 className="text-2xl font-semibold">{isEnglish ? "Completing sign in" : "正在完成登录"}</h1><p className="mt-3 text-sm text-muted-foreground">{isEnglish ? "Please wait while we verify the OAuth callback." : "请稍候，系统正在校验 OAuth 回调。"}</p><div className="mt-8"><OAuthCallbackHandler locale={isEnglish ? "en-US" : "zh-CN"} /></div></main>
}
