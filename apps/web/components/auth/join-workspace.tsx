"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { AuthError, getAuthSession, type AuthSession } from "../../../../packages/api-client/src/auth"
import { acceptInvitation, previewInvitation, type InvitationPreview } from "../../../../packages/api-client/src/team"
import { localeAuthPath } from "@/lib/locale-auth"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"

const roles = { owner: "所有者", admin: "管理员", member: "成员" }
export function JoinWorkspace({ locale }: { locale?: string } = {}) {
  const [preview, setPreview] = useState<InvitationPreview | null>(null)
  const [session, setSession] = useState<AuthSession | null>(null)
  const [pending, setPending] = useState(true)
  const [error, setError] = useState("")
  const token = useRef("")
  const [registrationURL, setRegistrationURL] = useState("")
  const key = useRef<string | null>(null)
  const generation = useRef(0)
  const read = useCallback(async () => {
    const current = ++generation.current
    token.current = new URL(window.location.href).searchParams.get("token") ?? ""
    try {
      const [invitation, account] = await Promise.all([
        token.current ? previewInvitation(token.current) : Promise.reject(new AuthError("INVALID_INPUT")),
        getAuthSession("user").catch(reason => {
          if (reason instanceof AuthError && reason.code === "UNAUTHENTICATED") return null
          throw reason
        }),
      ])
      if (current !== generation.current) return
      setPreview(invitation); setSession(account)
      setRegistrationURL(`${localeAuthPath(locale ?? "zh-CN", "register")}?token=${encodeURIComponent(token.current)}`)
    } catch (reason) {
      if (current === generation.current) setError(reason instanceof AuthError ? reason.message : "读取失败，请重新读取邀请。")
    } finally { if (current === generation.current) setPending(false) }
  }, [locale])
  useEffect(() => {
    void read()
    const cancel = () => { generation.current++ }
    return cancel
  }, [read])
  async function accept() {
    if (pending || !preview || !session) return
    const current = generation.current
    key.current ??= crypto.randomUUID()
    setPending(true); setError("")
    try {
      const result = await acceptInvitation(token.current, key.current)
      if (current !== generation.current) return
      window.history.replaceState(null, "", window.location.pathname)
      window.location.replace(userWorkspacePath(locale ?? "zh-CN", result.workspaceId, "settings"))
    } catch (reason) {
      if (current === generation.current) {
        setError(reason instanceof AuthError ? reason.message : "连接失败，请重试；若已加入，可从空间列表进入。")
        setPending(false)
      }
    }
  }
  const matches = !!session && session.email.toLowerCase() === preview?.email.toLowerCase()
  return <div className="space-y-5">
    {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
      {preview ? <>
      <div className="space-y-3 rounded-lg bg-muted p-4 text-sm"><p className="text-lg font-semibold">{preview.workspaceName}</p><p>受邀邮箱：{preview.email}</p><p>加入角色：{roles[preview.role]}</p><p className="text-muted-foreground">有效至 {new Date(preview.expiresAt).toLocaleString("zh-CN")}（本机时间）</p></div>
      <p className="text-sm leading-6 text-muted-foreground">打开链接不会加入空间。请核对邀请，并使用受邀邮箱的账号明确确认。</p>
      {session ? matches ? <><p className="text-sm">当前账号：{session.email}</p><Button className="w-full" disabled={pending} onClick={() => void accept()}>{pending ? "正在加入…" : "确认加入空间"}</Button></> : <p role="status" className="text-sm leading-6">当前登录的是 {session.email}，与受邀邮箱不符。请在登录页退出后切换到受邀账号，再返回此页重新读取。</p> : <div className="space-y-3 text-sm"><p>已有账号请先登录；尚无账号可使用本邀请完成注册。</p><a href={localeAuthPath(locale ?? "zh-CN", "login")} target="_blank" rel="noopener noreferrer" className="block underline">在新标签页登录</a><a href={registrationURL} className="block underline" referrerPolicy="no-referrer">首次使用，验证邮箱并注册</a></div>}
      {session && !matches && <a href={localeAuthPath(locale ?? "zh-CN", "login")} target="_blank" rel="noopener noreferrer" className="block text-sm underline">打开登录页</a>}
    </> : <p className="text-sm leading-6 text-muted-foreground">{pending ? "正在核对邀请…" : "邀请可能已过期、撤销、失效或被接受。请联系邀请人；已加入的空间可从空间列表进入。"}</p>}
    <Button variant="outline" disabled={pending} onClick={() => { setPending(true); setError(""); setPreview(null); setSession(null); void read() }}>重新读取邀请与登录状态</Button>
    <a href={userAppPath(locale ?? "zh-CN")} className="block text-sm underline">前往空间列表</a>
  </div>
}
