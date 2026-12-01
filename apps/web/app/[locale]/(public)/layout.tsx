import { Suspense } from "react"
import { Link } from "@/i18n/navigation"
import { resolveSiteConfig } from "@/lib/site-config"
import { DefaultWorkspaceSession } from "@/components/auth/default-workspace-context"
import { LocaleSwitcher } from "@/components/locale-switcher"
import { getTranslations } from "next-intl/server"

export default async function PublicLocaleLayout({ children, params }: Readonly<{ children: React.ReactNode; params: Promise<{ locale: string }> }>) {
  const { locale } = await params
  const config = resolveSiteConfig()
  const t = await getTranslations({ locale, namespace: "public.navigation" })
  return <div className="min-h-svh bg-background text-foreground">
    <header className="border-b">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-4 sm:px-6">
        <Link locale={locale} href="/" className="font-semibold tracking-tight">{config.brandName}</Link>
        <nav aria-label={t("ariaLabel")} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-muted-foreground">
          <Link locale={locale} href="/pricing">{t("pricing")}</Link>
          <Link locale={locale} href="/blog">{t("blog")}</Link>
          <Link locale={locale} href="/docs">{t("docs")}</Link>
          <Link locale={locale} href="/app">{t("dashboard")}</Link>
          <Link locale={locale} href="/login">{t("signIn")}</Link>
        </nav>
        <Suspense fallback={null}><LocaleSwitcher locale={locale} enabledLocales={config.locales} /></Suspense>
      </div>
    </header>
    <DefaultWorkspaceSession>{children}</DefaultWorkspaceSession>
  </div>
}
