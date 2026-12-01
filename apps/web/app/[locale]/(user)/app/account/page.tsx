import { PersonalAccount } from "@/components/account/personal-account"
import { resolveSiteConfig } from "@/lib/site-config"

export default async function AccountPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <PersonalAccount locale={locale} enabledLocales={resolveSiteConfig().locales} />
}
