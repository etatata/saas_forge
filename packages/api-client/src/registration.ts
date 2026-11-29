import type { components } from "./schema.d.ts"
import { siteJSON } from "./auth.ts"
export type InvitedRegistrationInput = components["schemas"]["InvitedRegistrationInput"]
export type PublicRegistrationInput = components["schemas"]["PublicRegistrationInput"]
export type PublicRegistrationResult = components["schemas"]["PublicRegistrationResult"]
export type RegistrationResult = components["schemas"]["RegistrationResult"]
export async function registerPublic(input: PublicRegistrationInput, key: string, transport: typeof fetch = fetch): Promise<PublicRegistrationResult> {
  return await siteJSON("user", "/api/v1/auth/register", "POST", input, { "Idempotency-Key": key }, undefined, transport) as PublicRegistrationResult
}
export async function registerInvited(input: InvitedRegistrationInput, key: string, transport: typeof fetch = fetch): Promise<RegistrationResult> {
  return await siteJSON("user", "/api/v1/auth/register", "POST", input, { "Idempotency-Key": key }, undefined, transport) as RegistrationResult
}
