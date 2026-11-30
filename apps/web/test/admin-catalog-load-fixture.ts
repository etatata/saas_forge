export * from "../components/admin/console-kit.tsx"

// Server rendering does not run fetch effects. Supply the same keyed responses
// that the consoles receive from a successful load.
export const responses = new Map<string, unknown>()

export function useConsoleLoad(_load: unknown, key: string) {
  return {
    state: { status: "ready", data: responses.get(key) ?? [] },
    reload: () => {},
  }
}
