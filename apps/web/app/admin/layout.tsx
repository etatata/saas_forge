import type { Metadata } from "next"

export const metadata: Metadata = { title: { default: "SaaSForge Admin", template: "%s · SaaSForge Admin" } }

export default function AdminLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return children
}
