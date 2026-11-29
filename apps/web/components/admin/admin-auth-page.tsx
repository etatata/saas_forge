import type { ReactNode } from "react"
import { ShieldCheck } from "lucide-react"
import { AdminLocaleProvider } from "./admin-locale-provider"

export function AdminAuthPage({ title, description, locale = "zh-CN", children }: { title: string; description?: string; locale?: string; children: ReactNode }) {
  return <AdminLocaleProvider locale={locale}>
    <div className="flex min-h-svh flex-col bg-muted/40 text-foreground">
      <header className="flex items-center gap-2 px-6 py-4">
        <span className="font-semibold">SaaSForge</span>
        <span className="rounded-md bg-muted px-2 py-0.5 text-xs text-muted-foreground">运营后台</span>
      </header>
      <main className="flex flex-1 items-start justify-center px-6 pt-12 pb-16">
        <section className="w-full max-w-md space-y-6 rounded-xl border bg-card p-8 text-card-foreground shadow-sm">
          <div className="space-y-2">
            <p className="flex items-center gap-2 text-sm font-medium text-primary"><ShieldCheck className="size-5" />仅内部</p>
            <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
            {description && <p className="text-sm leading-6 text-muted-foreground">{description}</p>}
          </div>
          {children}
        </section>
      </main>
    </div>
  </AdminLocaleProvider>
}
