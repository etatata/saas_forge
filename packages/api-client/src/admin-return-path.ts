// Accept only an absolute path that the browser will resolve inside the admin UI.
export function safeAdminReturnTo(value?: string | null): value is string {
  if (!value || !/^(?:\/admin|\/(?:zh-CN|en-US)\/admin)(?:[/?#]|$)/.test(value) || value.includes("\\")) return false
  const target = new URL(value, "https://admin.invalid")
  return target.pathname === "/admin" || target.pathname.startsWith("/admin/") || /^\/(?:zh-CN|en-US)\/admin(?:\/|$)/.test(target.pathname)
}
