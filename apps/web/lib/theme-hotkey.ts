type ThemeHotkeyEvent = {
  key?: string
  defaultPrevented?: boolean
  repeat?: boolean
  metaKey?: boolean
  ctrlKey?: boolean
  altKey?: boolean
}

function matchesThemeHotkey(event: ThemeHotkeyEvent) {
  if (event.defaultPrevented || event.repeat || event.metaKey || event.ctrlKey || event.altKey) {
    return false
  }

  return typeof event.key === "string" && event.key.toLowerCase() === "d"
}

export { matchesThemeHotkey }
