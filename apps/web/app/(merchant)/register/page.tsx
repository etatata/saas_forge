import { redirect } from "next/navigation"
import { legacyLocalePath } from "@/lib/locale-auth"

export default async function MerchantRegisterPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  redirect(legacyLocalePath("register", await searchParams))
}
