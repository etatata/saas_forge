import { PersonalAccount } from "@/components/account/personal-account"

export default async function AccountPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params
  return <PersonalAccount locale={locale} />
}
