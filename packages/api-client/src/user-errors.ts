import { announceSessionChange } from "./session-events.ts"
import { AuthError } from "./auth.ts"

export function notifyUserSessionLoss(error: unknown) {
  if (error instanceof AuthError && ["UNAUTHENTICATED", "AUTH_REQUIRED"].includes(error.code)) announceSessionChange("user")
}

export function userAccessLost(error: unknown) {
  return error instanceof AuthError && ["UNAUTHENTICATED", "AUTH_REQUIRED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
}
