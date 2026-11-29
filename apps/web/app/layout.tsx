import { Geist_Mono, Inter } from "next/font/google"
import { headers } from "next/headers"

import "./globals.css"
import { ThemeProvider } from "@/components/theme-provider"
import { cn } from "@/lib/utils";
import { resolvePublishedThemeKey } from "@/lib/design-system/server"
import { localeRequestHeader, resolveDocumentLocale } from "@/lib/i18n"

const inter = Inter({subsets:['latin'],variable:'--font-sans'})

const fontMono = Geist_Mono({
  subsets: ["latin"],
  variable: "--font-mono",
})

export default async function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode
}>) {
  const requestHeaders = await headers()
  const nonce = requestHeaders.get("x-nonce") ?? undefined
  const locale = resolveDocumentLocale(requestHeaders.get(localeRequestHeader))
  const themeKey = await resolvePublishedThemeKey()
  return (
    <html
      lang={locale}
      suppressHydrationWarning
      data-theme={themeKey}
      className={cn("antialiased", fontMono.variable, "font-sans", inter.variable)}
    >
      <body>
        <ThemeProvider nonce={nonce} themeKey={themeKey}>{children}</ThemeProvider>
      </body>
    </html>
  )
}
