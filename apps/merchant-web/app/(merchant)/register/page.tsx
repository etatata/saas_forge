import type { Metadata } from "next"
import { InvitedRegistration } from "@/components/auth/invited-registration"
export const metadata: Metadata = { title: "受邀注册 · 店映 AI" }
export default function Page() {
  return <main className="flex min-h-svh items-center justify-center bg-background px-6 py-10 text-foreground"><section className="w-full max-w-sm space-y-6 rounded-xl border bg-card p-8 text-card-foreground shadow-sm"><div className="space-y-2"><p className="text-sm font-medium text-primary">店映 AI</p><h1 className="text-2xl font-semibold tracking-tight">受邀注册</h1></div><InvitedRegistration /></section></main>
}
