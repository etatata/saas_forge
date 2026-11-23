import type { KeyboardEvent } from "react"

export function cycleDialogFocus(event: KeyboardEvent<HTMLDialogElement>) {
  if (event.key !== "Tab") return
  const dialog = event.currentTarget
  const controls = Array.from(dialog.querySelectorAll<HTMLElement>("button,input,select,textarea,a[href],[tabindex]"))
    .filter(element => element.tabIndex >= 0 && !element.matches(":disabled") && element.getClientRects().length > 0)
  const first = controls[0]
  const last = controls.at(-1)
  if (!first || !last) {
    event.preventDefault()
    dialog.focus()
  } else if (event.shiftKey && dialog.ownerDocument.activeElement === first) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && dialog.ownerDocument.activeElement === last) {
    event.preventDefault()
    first.focus()
  }
}
