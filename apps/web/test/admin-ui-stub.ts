import { createElement } from "react"

function element({ children, ...props }: { children?: React.ReactNode; [key: string]: unknown }, tag: string) {
  return createElement(tag, props, children)
}

export function Button(props: Record<string, unknown>) { return element(props, "button") }
export function Input(props: Record<string, unknown>) { return element(props, "input") }
export function Building2(props: Record<string, unknown>) { return element(props, "span") }
export function Boxes(props: Record<string, unknown>) { return element(props, "span") }
export function Settings2(props: Record<string, unknown>) { return element(props, "span") }
export function KeyRound(props: Record<string, unknown>) { return element(props, "span") }
export function LayoutDashboard(props: Record<string, unknown>) { return element(props, "span") }
export function UserRound(props: Record<string, unknown>) { return element(props, "span") }
export function UsersRound(props: Record<string, unknown>) { return element(props, "span") }
