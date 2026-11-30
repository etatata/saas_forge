import { Input as InputPrimitive } from "@base-ui/react/input"
import { cn } from "cn"

export function Input({ className, ...props }: InputPrimitive.Props) {
  return <InputPrimitive data-slot="input" className={cn("h-10 pointer-coarse:min-h-11 read-only:bg-muted/40 aria-invalid:border-destructive w-full rounded-lg border border-input bg-background px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50", className)} {...props} />
}
