import { Input as InputPrimitive } from "@base-ui/react/input"
import { cn } from "cn"

// Existing UI directory had Button only; this composes the installed Base UI input
// with the existing theme tokens rather than introducing a second component system.
export function Input({ className, ...props }: InputPrimitive.Props) {
  return <InputPrimitive data-slot="input" className={cn("h-10 w-full rounded-lg border border-input bg-background px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50", className)} {...props} />
}
