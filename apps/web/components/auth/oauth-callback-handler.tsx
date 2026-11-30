"use client"

import { useEffect, useRef, useState } from "react"
import { AuthError, completeOAuth } from "../../../../packages/api-client/src/auth"
import { isOAuthProvider, oauthStorageKey, type OAuthStorage } from "@/lib/oauth"
import { useAfterUserSignIn } from "./default-workspace-context"

export function OAuthCallbackHandler({ locale }: { locale: "zh-CN" | "en-US" }) {
  const finish = useAfterUserSignIn()
  const exchange = useRef<ReturnType<typeof completeOAuth> | null>(null)
  const [error, setError] = useState("")

  useEffect(() => {
    let active = true
    async function consume() {
      const url = new URL(window.location.href)
      const code = url.searchParams.get("code")
      const state = url.searchParams.get("state")
      const provider = url.searchParams.get("provider")
      let stored: OAuthStorage | null = null
      try {
        const raw = window.sessionStorage.getItem(oauthStorageKey)
        if (raw) stored = JSON.parse(raw) as OAuthStorage
      } catch {
        stored = null
      }
      const selectedProvider = isOAuthProvider(provider) ? provider : stored?.provider
      if (url.searchParams.get("error") || !code || !state || !selectedProvider || !stored?.redirectURI || !stored.codeVerifier) {
        if (active) setError("OAuth 登录链接无效或已过期，请返回登录页重试。")
        return
      }
      try {
        exchange.current ??= completeOAuth("user", selectedProvider, { code, state, redirectURI: stored.redirectURI, codeVerifier: stored.codeVerifier })
        await exchange.current
        if (!active) return
        window.sessionStorage.removeItem(oauthStorageKey)
        await finish(locale, url.searchParams.get("returnTo") ?? stored.returnTo, () => active)
      } catch (reason) {
        if (active) setError(reason instanceof AuthError ? reason.message : "OAuth 登录失败，请返回登录页重试。")
      }
    }
    void consume()
    return () => { active = false }
  }, [finish, locale])

  return error ? <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p> : <p role="status" className="text-sm text-muted-foreground">正在完成登录…</p>
}
