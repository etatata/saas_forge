import { UserBoundary } from "@/components/auth/user-boundary"

export default function UserAppLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <UserBoundary>{children}</UserBoundary>
}
