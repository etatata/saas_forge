import { redirect } from "next/navigation"
import { legacyLocalePath } from "@/lib/locale-auth"

export default async function MerchantJoinPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  redirect(legacyLocalePath("join", await searchParams))
}
