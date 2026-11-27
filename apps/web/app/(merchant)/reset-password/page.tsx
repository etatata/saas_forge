import { redirect } from "next/navigation"
import { legacyLocalePath } from "@/lib/locale-auth"

export default async function MerchantResetPasswordPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  redirect(legacyLocalePath("reset-password", await searchParams))
}
