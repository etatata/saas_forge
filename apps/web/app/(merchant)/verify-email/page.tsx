import { redirect } from "next/navigation"
import { legacyLocalePath } from "@/lib/locale-auth"

export default async function MerchantVerifyEmailPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  redirect(legacyLocalePath("verify-email", await searchParams))
}
