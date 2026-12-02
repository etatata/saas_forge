import "./admin-render-hooks.ts"
import assert from "node:assert/strict"
import * as moduleAPI from "node:module"
import { readFileSync } from "node:fs"
import test from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"

type Resolve = (name: string, context: { parentURL?: string }) => { url: string; shortCircuit?: boolean }
const { registerHooks } = moduleAPI as typeof moduleAPI & {
  registerHooks(hooks: { resolve(name: string, context: { parentURL?: string }, next: Resolve): ReturnType<Resolve> }): void
}
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === "lucide-react") return nextResolve(specifier, { ...context, parentURL: new URL("../node_modules/react/package.json", import.meta.url).href })
    if (specifier === "next/link") return nextResolve("next/link.js", { ...context, parentURL: new URL("../node_modules/react/package.json", import.meta.url).href })
    if (specifier === "@/components/auth/default-workspace-context") return {
      url: 'data:text/javascript,export function useDefaultWorkspace(){return {status:"ready",workspace:{id:"preferred"}}}',
      shortCircuit: true,
    }
    return nextResolve(specifier, context)
  },
})
const { UserSidebar } = await import("../components/user-sidebar.tsx")

function paths(section: "ai" | "settings" | "team") {
  const html = renderToStaticMarkup(createElement(UserSidebar, { section, locale: "en-US", workspaceId: "current" }))
  return Array.from(html.matchAll(/href="([^"]+)"/g), match => match[1])
}

test("workspace menus resolve to the preference and account links remain user-scoped", () => {
  const hrefs = paths("ai")
  for (const suffix of ["ai", "credits", "billing", "notifications", "settings"]) {
    assert.ok(hrefs.includes("/en-US/app/workspaces/preferred/" + suffix), suffix)
  }
  assert.ok(hrefs.includes("/en-US/app/account"))
  assert.ok(!hrefs.includes("/en-US/app"))
})
test("settings retains the workspace being edited while its other menus target the preference", () => {
  for (const section of ["settings", "team"] as const) {
    const hrefs = paths(section)
    assert.ok(hrefs.includes("/en-US/app/workspaces/current/settings"))
    assert.ok(hrefs.includes("/en-US/app/workspaces/preferred/ai"))
  }
})

test("settings and sidebar hide the team entry while the protected direct route exists", () => {
  assert.ok(!paths("settings").some(path => path.endsWith("/settings/team")))
  const settings = readFileSync(new URL("../components/workspaces/workspace-settings.tsx", import.meta.url), "utf8")
  assert.doesNotMatch(settings, /href=\{userWorkspacePath\([^}]*"settings\/team"/)
  const route = readFileSync(new URL("../app/[locale]/(user)/app/workspaces/[wid]/settings/team/page.tsx", import.meta.url), "utf8")
  assert.match(route, /TeamSettings/)
})
