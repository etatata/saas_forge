"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { platformConfigAPI, type PlatformConfigVersion } from "../../../../packages/api-client/src/platform-config"
import { useAdminSession } from "./admin-boundary"

const namespaces = ["storage", "mail", "oauth", "platform"] as const
export function PlatformConfigConsole() {
  const session = useAdminSession()
  const [namespace, setNamespace] = useState<(typeof namespaces)[number]>("storage")
  const [current, setCurrent] = useState<PlatformConfigVersion | null>(null)
  const [history, setHistory] = useState<PlatformConfigVersion[]>([])
  const [payload, setPayload] = useState("{}")
  const [status, setStatus] = useState("")
  const canRead = session.permissions.includes("platform-config.read")
  const canWrite = session.permissions.includes("platform-config.configure")
  async function load() { if (!canRead) return; setStatus("加载中…"); try { const [value, versions] = await Promise.all([platformConfigAPI.current(namespace), platformConfigAPI.history(namespace)]); setCurrent(value); setHistory(versions.items); setPayload(JSON.stringify(value.payload, null, 2)); setStatus("") } catch { setStatus("读取配置失败") } }
  async function save() { if (!canWrite) return; try { const draft = await platformConfigAPI.draft(namespace, JSON.parse(payload), "后台配置更新", `draft-${namespace}-${Date.now()}`); setHistory(items => [draft, ...items.filter(item => item.revision !== draft.revision)]); setStatus("草稿已保存") } catch { setStatus("草稿保存失败") } }
  async function probe() { if (!canWrite) return; try { await platformConfigAPI.test(namespace, JSON.parse(payload)); setStatus("探测通过") } catch { setStatus("探测失败，配置未发布") } }
  async function publish(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.publish(namespace, version.revision, current.revision, version.reason || "后台发布", `publish-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus("已发布") } catch { setStatus("发布失败，当前版本未改变") } }
  async function rollback(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.rollback(namespace, version.revision, current.revision, "后台回退", `rollback-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus("已回退") } catch { setStatus("回退失败，当前版本未改变") } }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">平台配置</h1><p className="text-sm text-muted-foreground">按 namespace 管理存储、邮件、OAuth 和平台参数。凭据只支持写入并以脱敏标识展示。</p></header>
    {!canRead ? <p role="alert">当前账号没有 platform-config.read 权限。</p> : <><div className="flex flex-wrap gap-2" role="tablist">{namespaces.map(item => <Button key={item} variant={item === namespace ? "default" : "outline"} onClick={() => { setNamespace(item); setCurrent(null); setStatus("") }}>{item}</Button>)}</div>
      <section className="space-y-4 rounded-xl border p-5"><div className="flex items-center justify-between"><h2 className="font-semibold">{namespace} 当前版本</h2><Button variant="outline" onClick={() => void load()}>读取</Button></div>{current && <p className="text-sm text-muted-foreground">revision {current.revision} · {current.state} · {current.reason}</p>}<label className="grid gap-2 text-sm">配置 JSON<textarea className="min-h-64 rounded-md border bg-background p-3 font-mono text-sm" value={payload} onChange={event => setPayload(event.target.value)} disabled={!canWrite} /></label>{canWrite && <div className="flex gap-2"><Button onClick={() => void save()}>保存草稿</Button><Button variant="outline" onClick={() => void probe()}>测试配置</Button></div>}{status && <p role="status" className="text-sm">{status}</p>}</section>
      {history.length > 0 && <section className="space-y-3"><h2 className="font-semibold">版本历史</h2><ul className="divide-y rounded-xl border">{history.map(version => <li key={version.revision} className="flex flex-wrap items-center justify-between gap-3 p-4"><span className="text-sm">v{version.revision} · {version.state} · {version.reason}</span><span className="flex gap-2">{canWrite && version.state === "draft" && <Button size="sm" onClick={() => void publish(version)}>发布</Button>}{canWrite && version.state === "published" && current && version.revision !== current.revision && <Button size="sm" variant="outline" onClick={() => void rollback(version)}>回退</Button>}</span></li>)}</ul></section>}</>}
  </div>
}
