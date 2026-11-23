import type { Metadata } from "next"
import { AuthPanel } from "@/components/auth/auth-panel"

export const metadata: Metadata = { title: "登录 · 店映 AI" }

export default function MerchantLoginPage() {
  return (
    <main className="flex min-h-svh items-center justify-center bg-background px-6 text-foreground">
      <section className="w-full max-w-sm space-y-6 rounded-xl border bg-card p-8 text-card-foreground shadow-sm">
        <div className="space-y-2">
          <p className="text-sm font-medium text-primary">店映 AI</p>
          <h1 className="text-2xl font-semibold tracking-tight">欢迎回来</h1>
          <p className="text-sm leading-6 text-muted-foreground">使用受邀账号进入商家工作台。</p>
        </div>
        <AuthPanel domain="merchant" />
        <p className="text-xs leading-5 text-muted-foreground">仅向受邀用户开放，不提供公开注册。</p>
      </section>
    </main>
  )
}
