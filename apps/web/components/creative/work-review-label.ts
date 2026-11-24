export type WorkTaskIdentity = {
  taskKind: string
  variantKey?: string
}

export function workTaskLabel(identity: WorkTaskIdentity): string {
  if (identity.taskKind === "variant") return `批量变体 · ${identity.variantKey ?? ""}`
  if (identity.taskKind === "batch_parent") return "批量父任务"
  return "单片"
}
