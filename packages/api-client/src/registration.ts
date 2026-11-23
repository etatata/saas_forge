import type { components } from "./schema.d.ts"
import { siteJSON } from "./auth.ts"
export type InvitedRegistrationInput = components["schemas"]["InvitedRegistrationInput"]
export type RegistrationResult = components["schemas"]["RegistrationResult"]
export async function registerInvited(input: InvitedRegistrationInput, key: string, transport: typeof fetch = fetch): Promise<RegistrationResult> {
  return await siteJSON("merchant", "/api/v1/auth/register", "POST", input, { "Idempotency-Key": key }, undefined, transport) as RegistrationResult
}
