import type { Metadata } from "next"

export const metadata: Metadata = { title: { default: "店映 AI · 运营后台", template: "%s · 店映 AI 运营后台" } }

export default function AdminLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return children
}
