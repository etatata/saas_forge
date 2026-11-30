"use client"

import { useState } from "react"
import { adminSiteDesignAction, type SiteDesignInput } from "../../../../packages/api-client/src/site-design"
import { useAdminCopy } from "./console-kit"

const initial: SiteDesignInput = { environment: "development", scope_type: "global", scope_id: "global", locale: "zh-CN", theme_key: "saasforge-default", template_key: "default", version: 1, reason: "", idempotency_key: "" }

export function SiteDesignConsole() {
  const { t } = useAdminCopy()
  const [input, setInput] = useState<SiteDesignInput>(initial)
  const [idempotencySeed] = useState(() => crypto.randomUUID())
  const [status, setStatus] = useState("")
  const [error, setError] = useState("")
  const update = <K extends keyof SiteDesignInput>(key: K, value: SiteDesignInput[K]) => setInput((current) => ({ ...current, [key]: value }))
  const run = async (action: "draft" | "validate" | "publish" | "revoke" | "rollback") => {
    setError(""); setStatus("")
    const idempotencyKey = input.idempotency_key || `site-design-${action}-${idempotencySeed}`
    try {
      const response = await adminSiteDesignAction(action, { ...input, idempotency_key: idempotencyKey })
      setInput((current) => ({ ...current, idempotency_key: idempotencyKey })); setStatus(response.status)
    } catch (cause) { setError(cause instanceof Error ? cause.message : "操作失败，请重试") }
  }
  return <section aria-labelledby="site-design-title" className="space-y-6">
    <div><h1 id="site-design-title" className="text-3xl font-semibold">{t("design.title")}</h1><p className="mt-2 text-muted-foreground">{t("design.description")}</p></div>
    <div className="grid gap-4 rounded-xl border p-5 sm:grid-cols-2">
      <label className="grid gap-2 text-sm">环境<input className="rounded-md border bg-background px-3 py-2" value={input.environment} onChange={(event) => update("environment", event.target.value)} /></label>
      <label className="grid gap-2 text-sm">Scope<select className="rounded-md border bg-background px-3 py-2" value={input.scope_type} onChange={(event) => update("scope_type", event.target.value as SiteDesignInput["scope_type"])}><option value="global">global</option><option value="workspace">workspace</option></select></label>
      <label className="grid gap-2 text-sm">Scope ID<input className="rounded-md border bg-background px-3 py-2" value={input.scope_id} onChange={(event) => update("scope_id", event.target.value)} /></label>
      <label className="grid gap-2 text-sm">Locale<select className="rounded-md border bg-background px-3 py-2" value={input.locale} onChange={(event) => update("locale", event.target.value as SiteDesignInput["locale"])}><option value="zh-CN">zh-CN</option><option value="en-US">en-US</option></select></label>
      <label className="grid gap-2 text-sm">主题<select className="rounded-md border bg-background px-3 py-2" value={input.theme_key} onChange={(event) => update("theme_key", event.target.value as SiteDesignInput["theme_key"])}><option value="saasforge-default">SaaSForge Default</option><option value="saasforge-midnight">SaaSForge Midnight</option></select></label>
      <label className="grid gap-2 text-sm">模板<select className="rounded-md border bg-background px-3 py-2" value={input.template_key} onChange={(event) => update("template_key", event.target.value as SiteDesignInput["template_key"])}><option value="default">Default landing</option></select></label>
      <label className="grid gap-2 text-sm">版本<input type="number" min={1} className="rounded-md border bg-background px-3 py-2" value={input.version} onChange={(event) => update("version", Number(event.target.value))} /></label>
      <label className="grid gap-2 text-sm sm:col-span-2">原因<textarea className="min-h-20 rounded-md border bg-background px-3 py-2" value={input.reason} onChange={(event) => update("reason", event.target.value)} /></label>
    </div>
    <div className="flex flex-wrap gap-3" aria-label={t("design.actions")}>
      {(["draft", "validate", "publish", "revoke", "rollback"] as const).map((action) => <button key={action} type="button" className="rounded-md border px-4 py-2 text-sm font-medium hover:bg-accent focus-visible:outline-2" onClick={() => void run(action)}>{t(`design.${action}`)}</button>)}
    </div>
    <div aria-live="polite" role={error ? "alert" : undefined}>{error ? <p className="text-sm text-destructive">{error}</p> : status ? <p className="text-sm text-primary">操作状态：{status}</p> : null}</div>
  </section>
}
