import { MerchantBoundary } from "@/components/auth/merchant-boundary"

export default function MerchantLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <MerchantBoundary>{children}</MerchantBoundary>
}
