"use client"
import { platformConfigAPI } from "../../../../packages/api-client/src/platform-config"
import { adminLocalePath } from "@/lib/admin-locale"
import { useAdminSession } from "./admin-boundary"
import { Forbidden, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

export function ProvidersConsole() {
  const { locale, t } = useAdminCopy()
  const { permissions } = useAdminSession()
  const canRead = permissions.includes("catalog.read")
  const list = useConsoleLoad(canRead ? signal => platformConfigAPI.providers(signal) : null, String(canRead))
  if (!canRead) return <Forbidden permission="catalog.read" />
  return <section className="space-y-5"><h1 className="text-2xl font-semibold">{t("providers.title")}</h1>
    <LoadState state={list.state} permission="catalog.read" onRetry={list.reload}>{overview =>
      <ul className="divide-y rounded-lg border">{overview.items.map(item =>
        <li key={item.namespace} className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div><h2 className="font-semibold">{item.provider}</h2><p>{t(`aiSource.${item.source}`)} · {t(`aiProbe.${item.probeStatus}`)}{item.revision > 0 && ` · v${item.revision}`}</p></div>
          {permissions.includes("platform-config.read") && <a className="underline" href={adminLocalePath(locale, "platform-config") + "?provider=" + item.provider}>{t("aiConfig.open")}</a>}
        </li>)}</ul>}
    </LoadState>
  </section>
}
