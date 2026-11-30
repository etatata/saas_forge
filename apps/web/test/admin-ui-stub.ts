import { createElement } from "react"

function element({ children, ...props }: { children?: React.ReactNode; [key: string]: unknown }, tag: string) {
  return createElement(tag, props, children)
}

export function Button(props: Record<string, unknown>) { return element(props, "button") }
export function Input(props: Record<string, unknown>) { return element(props, "input") }
