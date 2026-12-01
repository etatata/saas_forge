import { createContext, createElement, useContext, type ReactNode } from "react"

type Messages = Record<string, unknown>
type Params = Record<string, unknown> | undefined
const Context = createContext<{ locale: string; messages: Messages }>({ locale: "zh-CN", messages: {} })

function readMessage(messages: unknown, key: string) {
  let current = messages
  for (const segment of key.split(".")) {
    if (!current || typeof current !== "object" || Array.isArray(current)) return key
    current = (current as Messages)[segment]
  }
  return typeof current === "string" ? current : key
}

function format(message: string, params: Params) {
  return params ? message.replace(/\{([a-zA-Z0-9_]+)\}/g, (_, key: string) => String(params[key] ?? `{${key}}`)) : message
}

export function NextIntlClientProvider({ locale, messages, children }: { locale: string; messages: Messages; children: ReactNode }) {
  return createElement(Context.Provider, { value: { locale, messages } }, children)
}

export function useLocale() {
  return useContext(Context).locale
}

export function useTranslations(namespace?: string) {
  const context = useContext(Context)
  return (key: string, params?: Params) => format(readMessage(context.messages, namespace ? `${namespace}.${key}` : key), params)
}
