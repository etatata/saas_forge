"use client"
import { consoleNavigationGroups } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"

export function AdminOverview() {
  const { permissions } = useAdminSession()
  const groups = consoleNavigationGroups(permissions)
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">运营后台</h1><p className="text-sm text-muted-foreground">选择业务模块查看当前数据。操作权限由服务端实时核对。</p></header>
    {groups.length ? <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{groups.map(group => <section key={group.id} className="space-y-3 rounded-xl border p-5"><h2 className="font-semibold">{group.label}</h2><ul className="space-y-2">{group.items.map(item => <li key={item.href}>{item.available === false ? <span className="text-sm text-muted-foreground">{item.label} · 暂未开放</span> : <a className="text-sm text-primary underline" href={item.href}>{item.label}</a>}</li>)}</ul></section>)}</div> : <p className="text-sm text-muted-foreground">当前账号暂无业务模块权限，请联系管理员。</p>}
    <a href="/admin/login" className="text-sm text-primary underline">账号与安全</a></div>
}
