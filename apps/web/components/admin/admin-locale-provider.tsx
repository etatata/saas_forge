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

export function AdminLocaleProvider({ locale, children }: { locale: string; children: ReactNode }) {
  const value = useMemo(() => createAdminLocaleValue(locale), [locale])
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
