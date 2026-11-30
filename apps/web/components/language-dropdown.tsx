"use client"

import { Check, ChevronDown } from "lucide-react"
import { useEffect, useId, useRef, useState, type MouseEvent } from "react"
import type { Locale } from "@/lib/i18n"

const languageNames = { "zh-CN": "简体中文", "en-US": "English" } satisfies Record<Locale, string>

type LanguageLink = { target: Locale; href: string }

type LanguageDropdownProps = {
  locale: Locale
  links: LanguageLink[]
  onNavigate?: (target: Locale, href: string) => void
}

export function LanguageDropdown({ locale, links, onNavigate }: LanguageDropdownProps) {
  const [open, setOpen] = useState(false)
  const nav = useRef<HTMLElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const listId = useId()

  useEffect(() => {
    if (!open) return
    function closeOnOutsidePress(event: PointerEvent) {
      if (event.target instanceof Node && !nav.current?.contains(event.target)) setOpen(false)
    }
    document.addEventListener("pointerdown", closeOnOutsidePress)
    return () => document.removeEventListener("pointerdown", closeOnOutsidePress)
  }, [open])

  function select(event: MouseEvent<HTMLAnchorElement>, { target, href }: LanguageLink) {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return
    setOpen(false)
    if (target === locale) {
      event.preventDefault()
      button.current?.focus()
    } else if (onNavigate) {
      event.preventDefault()
      onNavigate(target, href)
    }
  }

  if (links.length < 2) return null

  return (
    <nav
      ref={nav}
      aria-label={locale === "en-US" ? "Language" : "语言"}
      className="relative w-32 max-w-full text-sm"
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false)
      }}
      onKeyDown={event => {
        if (open && event.key === "Escape") {
          event.stopPropagation()
          setOpen(false)
          button.current?.focus()
        }
      }}
    >
      <button
        ref={button}
        type="button"
        aria-expanded={open}
        aria-controls={listId}
        className="flex min-h-10 pointer-coarse:min-h-11 w-full items-center justify-between gap-2 rounded-md border bg-background px-3 font-medium hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
        onClick={() => setOpen(!open)}
      >
        <span lang={locale}>{languageNames[locale]}</span>
        <ChevronDown aria-hidden="true" className={open ? "size-4 rotate-180" : "size-4"} />
      </button>
      <ul id={listId} hidden={!open} className="absolute inset-x-0 top-full z-50 mt-1 rounded-md border bg-popover p-1 text-popover-foreground shadow-md">
        {links.map(link => (
          <li key={link.target}>
            <a
              href={link.href}
              lang={link.target}
              hrefLang={link.target}
              aria-current={link.target === locale ? "page" : undefined}
              aria-label={languageNames[link.target]}
              className="flex min-h-10 pointer-coarse:min-h-11 items-center justify-between gap-1 rounded px-2 hover:bg-accent focus-visible:bg-accent focus-visible:outline-2 focus-visible:outline-ring"
              onClick={event => select(event, link)}
            >
              {languageNames[link.target]}
              {link.target === locale && <Check aria-hidden="true" className="size-4" />}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  )
}
