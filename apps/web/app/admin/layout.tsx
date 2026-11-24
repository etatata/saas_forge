import type { Metadata } from "next"

export const metadata: Metadata = { title: { default: "SaaSForge Admin", template: "%s · SaaSForge Admin" } }

export default function AdminLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <div className="min-h-svh bg-background text-foreground"><header className="border-b"><div className="mx-auto flex max-w-7xl items-center justify-between px-6 py-4"><a href="/admin" className="font-semibold">SaaSForge Admin</a><nav className="flex gap-4 text-sm text-muted-foreground"><a href="/admin/ai/providers">AI 供应商</a><a href="/admin/billing">支付</a><a href="/admin/content">内容</a><a href="/admin/audit">审计</a></nav></div></header>{children}</div>
}
