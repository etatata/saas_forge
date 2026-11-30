import { cloneElement, type AriaAttributes, type ReactElement, type ReactNode } from "react"

type FieldControl = AriaAttributes & { id?: string }

export function FormField({ id, label, description, error, children }: {
  id: string
  label: ReactNode
  description?: ReactNode
  error?: string
  children: ReactElement<FieldControl>
}) {
  const describedBy = [children.props["aria-describedby"], description && id + "-hint", error && id + "-error"].filter(Boolean).join(" ")
  return <div data-slot="field" className="grid gap-2 text-sm">
    <label data-slot="field-label" className="font-medium" htmlFor={id}>{label}</label>
    {cloneElement(children, { id, "aria-describedby": describedBy || undefined, "aria-invalid": error ? true : children.props["aria-invalid"] })}
    {description && <p id={id + "-hint"} className="text-muted-foreground">{description}</p>}
    {error && <p data-slot="field-error" id={id + "-error"} role="alert" className="text-destructive">{error}</p>}
  </div>
}
