import { adminLocalePath } from "../lib/admin-locale.ts"

export const adminSmokeRoutes = {
  auth: ["login", "activate", "reset-password", "verify-email"],
  console: [
    "",
    "users",
    "admins",
    "capabilities",
    "providers",
    "operating-parameters",
    "templates",
    "design",
    "explore-content",
    "orders",
    "refunds",
    "model-costs",
    "ai-calls",
    "ai-calls/attempt-1",
    "ai-calls/attempt-1/costs",
    "tickets",
  ],
} as const

export function adminSmokePath(locale: string, suffix: string) {
  return adminLocalePath(locale, suffix)
}
