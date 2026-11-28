import assert from "node:assert/strict"
import { test } from "node:test"
import { completeOAuth, consumeMagicLink, requestMagicLink, startOAuth } from "../src/auth.ts"

function transportFor(responses: Response[]) {
  const calls: { url: string; init: RequestInit }[] = []
  const transport: typeof fetch = async (url, init = {}) => {
    calls.push({ url: String(url), init })
    const response = responses.shift()
    if (!response) throw new Error("unexpected request")
    return response
  }
  return { calls, transport }
}

test("magic-link request sends locale and email after obtaining CSRF", async () => {
  const { calls, transport } = transportFor([
    Response.json({ csrfToken: "csrf-token" }),
    new Response(null, { status: 202 }),
  ])

  await requestMagicLink("zh-CN", "owner@example.test", transport)

  assert.equal(calls[0]?.url, "/api/v1/auth/csrf")
  assert.equal(calls[1]?.url, "/api/v1/auth/magic-link")
  assert.equal(calls[1]?.init.method, "POST")
  assert.equal(new Headers(calls[1]?.init.headers).get("X-CSRF-Token"), "csrf-token")
  assert.deepEqual(JSON.parse(String(calls[1]?.init.body)), { email: "owner@example.test", locale: "zh-CN" })
})

test("magic-link consume uses the token query and announces the new session", async () => {
  const { calls, transport } = transportFor([Response.json({ status: "authenticated" })])
  const result = await consumeMagicLink("merchant", "a token", transport)

  assert.deepEqual(result, { status: "authenticated" })
  assert.equal(calls[0]?.url, "/api/v1/auth/magic-link/consume?token=a+token")
  assert.equal(calls[0]?.init.method, "GET")
})

test("OAuth start carries redirect and PKCE verifier", async () => {
  const { calls, transport } = transportFor([Response.json({ state: "state-1", authorizationUrl: "https://idp.example/auth" })])
  const result = await startOAuth("merchant", "google", "https://app.example.test/zh-CN/oauth/callback", "verifier-1", transport)

  assert.deepEqual(result, { state: "state-1", authorizationUrl: "https://idp.example/auth" })
  assert.equal(calls[0]?.url, "/api/v1/auth/oauth/google/start?redirect_uri=https%3A%2F%2Fapp.example.test%2Fzh-CN%2Foauth%2Fcallback&code_verifier=verifier-1")
  assert.equal(calls[0]?.init.method, "GET")
})

test("OAuth callback sends state, code, redirect and verifier", async () => {
  const { calls, transport } = transportFor([Response.json({ status: "authenticated" })])
  const result = await completeOAuth("merchant", "github", {
    code: "code-1",
    state: "state-1",
    redirectURI: "https://app.example.test/en-US/oauth/callback",
    codeVerifier: "verifier-1",
  }, transport)

  assert.deepEqual(result, { status: "authenticated" })
  assert.equal(calls[0]?.url, "/api/v1/auth/oauth/github/callback?code=code-1&state=state-1&redirect_uri=https%3A%2F%2Fapp.example.test%2Fen-US%2Foauth%2Fcallback&code_verifier=verifier-1")
  assert.equal(calls[0]?.init.method, "GET")
})
