import { cookies } from "next/headers"
import { redirect } from "next/navigation"

export async function requireUserSession(locale: string) {
  const cookieStore = await cookies()
  if (!cookieStore.get("saasforge_session")?.value) {
    redirect(`/${locale}/login?returnTo=/${locale}/app`)
  }
}
