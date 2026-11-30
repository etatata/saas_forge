import { cookies } from "next/headers"
import { redirect } from "next/navigation"
import { userConsoleLoginPath, type ConsoleEntrySection, type ConsoleQuery } from "./user-surface"

export async function requireUserSession(locale: string, section: ConsoleEntrySection, searchParams: Promise<ConsoleQuery>) {
  if (!(await cookies()).get("saasforge_session")?.value) {
    redirect(userConsoleLoginPath(locale, section, await searchParams))
  }
}
