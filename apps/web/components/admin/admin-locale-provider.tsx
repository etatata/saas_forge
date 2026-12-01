"use client"

import { createContext, createElement, useContext, useMemo, type ReactNode } from "react"
import { resolveLocale, type Locale } from "@/lib/i18n"
import {
  adminErrorMessage,
  adminPermissionMessage,
  formatAdminMessage,
  getAdminMessage,
  getAdminMessages,
  type AdminMessageKey,
  type AdminMessages,
} from "@/lib/admin-messages"

type MessageParams = Record<string, string | number | boolean | null | undefined>
type RuntimeAdminMessages = Record<string, unknown>

export type AdminLocaleContextValue = {
  locale: Locale
  messages: AdminMessages
  t: (key: AdminMessageKey | string, params?: MessageParams) => string
  error: (code: string, params?: MessageParams) => string
  permission: (permission: string) => string
}

export const AdminLocaleContext = createContext<AdminLocaleContextValue | null>(null)

export function createAdminLocaleValue(requestedLocale: string): AdminLocaleContextValue {
  const locale = resolveLocale(requestedLocale)
  const messages = getAdminMessages(locale)
  return {
    locale,
    messages,
    t: (key, params) => getAdminMessage(locale, key, params),
    error: (code, params) => adminErrorMessage(locale, code, params),
    permission: permission => adminPermissionMessage(locale, permission),
  }
}

export function AdminLocaleProvider({ locale, messages: runtimeMessages, children }: { locale: string; messages?: RuntimeAdminMessages; children: ReactNode }) {
  const value = useMemo(() => {
    const legacy = createAdminLocaleValue(locale)
    const runtimeMessage = (key: string) => {
      let current: unknown = runtimeMessages
      const segments = key.split(".")
      for (const [index, segment] of segments.entries()) {
        if (!current || typeof current !== "object" || Array.isArray(current)) return undefined
        const object = current as Record<string, unknown>
        const remaining = segments.slice(index).join(".")
        if (typeof object[remaining] === "string") return object[remaining]
        current = object[segment]
      }
      return typeof current === "string" ? current : undefined
    }
    const t = (key: string, params?: MessageParams) => formatAdminMessage(runtimeMessage(key) ?? legacy.t(key, params), params)
    return {
      ...legacy,
      t: (key: AdminMessageKey | string, params?: MessageParams) => t(key, params),
      error: (code: string, params?: MessageParams) => t(`errors.${code}`, params),
      permission: (permission: string) => t(`permissions.${permission}`),
    }
  }, [locale, runtimeMessages])
  return createElement(AdminLocaleContext.Provider, { value }, children)
}

export function useAdminLocale(): AdminLocaleContextValue {
  const value = useContext(AdminLocaleContext)
  if (!value) throw new Error("useAdminLocale must be used inside AdminLocaleProvider")
  return value
}

export function useAdminMessages(): AdminMessages {
  return useAdminLocale().messages
}

export { formatAdminMessage }
