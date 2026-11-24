export type AdminRole = "owner" | "admin" | "support"

const items: ReadonlyArray<{ href: string; label: string; roles: readonly AdminRole[] }> = [
  { href: "/admin/ai/providers", label: "AI 供应商", roles: ["owner", "admin"] },
  { href: "/admin/billing", label: "支付与退款", roles: ["owner", "admin"] },
  { href: "/admin/credits", label: "Credits", roles: ["owner", "admin", "support"] },
  { href: "/admin/content", label: "内容", roles: ["owner", "admin", "support"] },
  { href: "/admin/audit", label: "审计", roles: ["owner", "admin", "support"] },
] as const

export function adminNavigation(role: AdminRole) {
  return items.filter((item) => item.roles.includes(role))
}
